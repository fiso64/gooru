// Package smartsearch finds pictures by what they show. The model runs in a
// helper process, which this package starts, asks and stops.
package smartsearch

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/gomlx/compute-onnx/support/protos"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

const externalFrom = 1024 // smaller weights stay in the graph file

// splitModel rewrites an ONNX file as a small graph plus a file of weights,
// without ever holding the weights in memory. With table set, the token table
// goes to its own file and its rows become an input of the model.
func splitModel(src, dst, table string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	weightsPath := dst + ".weights"
	weights, err := os.Create(weightsPath)
	if err != nil {
		return err
	}
	defer weights.Close()

	model := &protos.ModelProto{}
	var rest []byte
	graph := &protos.GraphProto{}
	var offset int64
	tokenTable := ""

	err = fields(in, 0, info.Size(), func(num protowire.Number, raw, start, end int64) error {
		if num != 7 { // everything but the graph is small
			b, err := section(in, raw, end)
			rest = append(rest, b...)
			return err
		}
		var other []byte
		if err := fields(in, start, end, func(num protowire.Number, raw, start, end int64) error {
			if num != 5 {
				b, err := section(in, raw, end)
				other = append(other, b...)
				return err
			}
			t := &protos.TensorProto{}
			var head []byte
			var dataStart, dataEnd int64
			if err := fields(in, start, end, func(num protowire.Number, raw, s, e int64) error {
				if num == 9 {
					dataStart, dataEnd = s, e
					return nil
				}
				b, err := section(in, raw, e)
				head = append(head, b...)
				return err
			}); err != nil {
				return err
			}
			if err := proto.Unmarshal(head, t); err != nil {
				return err
			}
			size := dataEnd - dataStart
			switch {
			case table != "" && size > 256<<20:
				if tokenTable != "" || len(t.Dims) != 2 || t.DataType != int32(protos.TensorProto_FLOAT) {
					return errors.New("unexpected token table")
				}
				tokenTable = t.Name
				return copyTo(table, in, dataStart, size)
			case size >= externalFrom:
				pad := (4096 - offset%4096) % 4096
				offset += pad
				if _, err := weights.Seek(offset, io.SeekStart); err != nil {
					return err
				}
				if _, err := io.Copy(weights, io.NewSectionReader(in, dataStart, size)); err != nil {
					return err
				}
				t.DataLocation = protos.TensorProto_EXTERNAL
				t.ExternalData = []*protos.StringStringEntryProto{
					{Key: "location", Value: filepath.Base(weightsPath)},
					{Key: "offset", Value: strconv.FormatInt(offset, 10)},
					{Key: "length", Value: strconv.FormatInt(size, 10)},
				}
				offset += size
			case size > 0:
				if t.RawData, err = section(in, dataStart, dataEnd); err != nil {
					return err
				}
			}
			graph.Initializer = append(graph.Initializer, t)
			return nil
		}); err != nil {
			return err
		}
		return proto.UnmarshalOptions{Merge: true}.Unmarshal(other, graph)
	})
	if err != nil {
		return err
	}
	if table != "" {
		if err := replaceLookup(graph, tokenTable); err != nil {
			return err
		}
	}
	if err := proto.Unmarshal(rest, model); err != nil {
		return err
	}
	model.Graph = graph
	out, err := proto.Marshal(model)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, out, 0o600)
}

func replaceLookup(g *protos.GraphProto, table string) error {
	for i, n := range g.Node {
		if table == "" || n.OpType != "Gather" || n.Input[0] != table {
			continue
		}
		dim := func(v int64) *protos.TensorShapeProto_Dimension {
			return &protos.TensorShapeProto_Dimension{Value: &protos.TensorShapeProto_Dimension_DimValue{DimValue: v}}
		}
		g.Input = []*protos.ValueInfoProto{{Name: n.Output[0], Type: &protos.TypeProto{Value: &protos.TypeProto_TensorType{TensorType: &protos.TypeProto_Tensor{
			ElemType: int32(protos.TensorProto_FLOAT),
			Shape:    &protos.TensorShapeProto{Dim: []*protos.TensorShapeProto_Dimension{dim(1), dim(TextLen), dim(VectorLen)}},
		}}}}}
		g.Node = append(g.Node[:i], g.Node[i+1:]...)
		return nil
	}
	return errors.New("the model has no token table lookup")
}

// fields calls f for each field between start and end: where it begins, and
// where its content begins and ends.
func fields(r io.ReaderAt, start, end int64, f func(num protowire.Number, raw, start, end int64) error) error {
	for pos := start; pos < end; {
		buf := make([]byte, 24)
		n, err := r.ReadAt(buf, pos)
		if err != nil && err != io.EOF {
			return err
		}
		buf = buf[:n]
		num, typ, tag := protowire.ConsumeTag(buf)
		if tag < 0 {
			return protowire.ParseError(tag)
		}
		body, stop := pos+int64(tag), int64(0)
		if typ == protowire.BytesType {
			size, l := protowire.ConsumeVarint(buf[tag:])
			if l < 0 {
				return protowire.ParseError(l)
			}
			body += int64(l)
			stop = body + int64(size)
		} else {
			l := protowire.ConsumeFieldValue(num, typ, buf[tag:])
			if l < 0 {
				return protowire.ParseError(l)
			}
			stop = body + int64(l)
		}
		if stop > end || stop < body {
			return fmt.Errorf("damaged model file at byte %d", pos)
		}
		if err := f(num, pos, body, stop); err != nil {
			return err
		}
		pos = stop
	}
	return nil
}

func section(r io.ReaderAt, start, end int64) ([]byte, error) {
	if end-start > 256<<20 {
		return nil, errors.New("unexpectedly large part in the model file")
	}
	b := make([]byte, end-start)
	_, err := r.ReadAt(b, start)
	if err == io.EOF {
		err = nil
	}
	return b, err
}

func copyTo(path string, r io.ReaderAt, start, size int64) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(f, 1<<20)
	_, err = io.Copy(w, io.NewSectionReader(r, start, size))
	return errors.Join(err, w.Flush(), f.Close())
}
