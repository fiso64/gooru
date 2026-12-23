// Package worker is the smart search helper process: it loads the model and
// answers questions on standard input until that is closed.
package worker

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"unicode/utf8"

	"github.com/gomlx/compute"
	_ "github.com/gomlx/compute/gobackend"
	"github.com/gomlx/go-huggingface/tokenizers/hftokenizer"
	"github.com/gomlx/gomlx/core/graph"
	"github.com/gomlx/gomlx/core/tensors"
	mlmodel "github.com/gomlx/gomlx/ml/model"
	"github.com/gomlx/onnx-gomlx/onnx/parser"
	"golang.org/x/image/draw"

	"gooru.local/internal/smartsearch"
)

// Serve answers questions with the model in dir. Each half of the model is
// loaded when it is first needed.
func Serve(dir string, in io.Reader, out io.Writer) error {
	runtime.GOMAXPROCS(min(runtime.GOMAXPROCS(0), physicalCores()))
	lowerPriority()
	s := &server{dir: dir}
	r := bufio.NewReader(in)
	for {
		kind, data, err := smartsearch.ReadMessage(r)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		vector, bad, err := s.answer(kind, data)
		if err != nil {
			return err
		}
		if bad != nil {
			err = smartsearch.WriteMessage(out, smartsearch.StatusFailed, []byte(bad.Error()))
		} else {
			answer := make([]byte, 0, 4*len(vector))
			for _, x := range vector {
				answer = binary.LittleEndian.AppendUint32(answer, math.Float32bits(x))
			}
			err = smartsearch.WriteMessage(out, smartsearch.StatusOK, answer)
		}
		if err != nil {
			return err
		}
	}
}

type server struct {
	dir     string
	visual  *net
	textual *net
	tokens  *hftokenizer.Tokenizer
	table   *os.File
}

// answer returns bad if only this question cannot be answered.
func (s *server) answer(kind byte, data []byte) (vector []float32, bad, err error) {
	switch kind {
	case smartsearch.KindImage:
		input, err := imageInput(data)
		if err != nil {
			return nil, err, nil
		}
		if s.visual == nil {
			if s.visual, err = load(filepath.Join(s.dir, "visual.onnx"), 1, 3, smartsearch.ImageSize, smartsearch.ImageSize); err != nil {
				return nil, nil, err
			}
		}
		vector, err = s.visual.run(input)
		return vector, nil, err
	case smartsearch.KindText:
		if s.textual == nil {
			if err := s.loadText(); err != nil {
				return nil, nil, err
			}
		}
		input, err := s.textInput(string(data))
		if err != nil {
			return nil, nil, err
		}
		vector, err = s.textual.run(input)
		return vector, nil, err
	}
	return nil, nil, fmt.Errorf("unknown question %q", kind)
}

func (s *server) loadText() (err error) {
	if s.tokens, err = hftokenizer.NewFromFile(nil, filepath.Join(s.dir, "tokenizer.json")); err != nil {
		return err
	}
	// The table is most of the model, and a text needs only a few of its rows.
	if s.table, err = os.Open(filepath.Join(s.dir, "tokens.f32")); err != nil {
		return err
	}
	s.textual, err = load(filepath.Join(s.dir, "textual.onnx"), 1, smartsearch.TextLen, smartsearch.VectorLen)
	return err
}

func (s *server) textInput(text string) ([]float32, error) {
	input := make([]float32, 0, smartsearch.TextLen*smartsearch.VectorLen)
	row := make([]byte, 4*smartsearch.VectorLen)
	for _, id := range tokenIDs(s.tokens, text) {
		if _, err := s.table.ReadAt(row, int64(id)*int64(len(row))); err != nil {
			return nil, err
		}
		for i := 0; i < len(row); i += 4 {
			input = append(input, math.Float32frombits(binary.LittleEndian.Uint32(row[i:])))
		}
	}
	return input, nil
}

const punctuation = "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"

// tokenIDs prepares text the way the model was trained: no punctuation, lower
// case, and a fixed number of tokens that ends in 1 and is filled up with 0.
func tokenIDs(tokens *hftokenizer.Tokenizer, text string) []int {
	text = strings.ToLower(strings.Map(func(r rune) rune {
		if r < utf8.RuneSelf && strings.ContainsRune(punctuation, r) {
			return -1
		}
		return r
	}, strings.Join(strings.Fields(text), " ")))
	ids := tokens.Encode(text)
	if len(ids) > smartsearch.TextLen {
		ids = append(ids[:smartsearch.TextLen-1:smartsearch.TextLen-1], 1)
	}
	return append(ids, make([]int, smartsearch.TextLen-len(ids))...)
}

// imageInput squeezes an image into the square the model takes.
func imageInput(data []byte) ([]float32, error) {
	const size = smartsearch.ImageSize
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	small := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(small, small.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(small, small.Bounds(), src, src.Bounds(), draw.Over, nil)
	input := make([]float32, 3*size*size)
	for i := range size * size {
		for channel := range 3 {
			input[channel*size*size+i] = float32(small.Pix[4*i+channel])/127.5 - 1
		}
	}
	return input, nil
}

// net is one half of the model.
type net struct {
	exec  *mlmodel.Exec
	shape []int
}

func load(path string, shape ...int) (*net, error) {
	m, err := parser.ParseFile(path)
	if err != nil {
		return nil, err
	}
	store := mlmodel.NewStore()
	if err := m.VariablesToScope(store.RootScope()); err != nil {
		return nil, err
	}
	backend, err := compute.NewWithConfig("go")
	if err != nil {
		return nil, err
	}
	names, _ := m.Inputs()
	exec, err := mlmodel.NewExec(backend, store, func(scope *mlmodel.Scope, in []*graph.Node) []*graph.Node {
		return m.CallGraph(scope, in[0].Graph(), map[string]*graph.Node{names[0]: in[0]})
	})
	if err != nil {
		return nil, err
	}
	n := &net{exec, shape}
	size := 1
	for _, d := range shape {
		size *= d
	}
	_, err = n.run(make([]float32, size)) // builds the graph
	debug.FreeOSMemory()                  // which takes much more memory than running it
	return n, err
}

func (n *net) run(input []float32) ([]float32, error) {
	in := tensors.FromFlatDataAndDimensions(input, n.shape...)
	defer in.MustFinalizeAll()
	out, err := n.exec.Exec(in)
	if err != nil {
		return nil, err
	}
	defer out[0].MustFinalizeAll()
	vector := tensors.MustCopyFlatData[float32](out[0])
	if len(vector) != smartsearch.VectorLen {
		return nil, fmt.Errorf("the model returned %d numbers", len(vector))
	}
	return vector, nil
}

// physicalCores counts them on Linux. The second thread of a core hardly helps.
func physicalCores() int {
	data, _ := os.ReadFile("/proc/cpuinfo")
	seen := map[string]bool{}
	physical := ""
	for line := range strings.Lines(string(data)) {
		key, value, _ := strings.Cut(line, ":")
		switch strings.TrimSpace(key) {
		case "physical id":
			physical = value
		case "core id":
			seen[physical+value] = true
		}
	}
	if len(seen) == 0 {
		return runtime.NumCPU()
	}
	return len(seen)
}
