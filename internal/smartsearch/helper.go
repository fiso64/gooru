package smartsearch

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Command is the hidden gooru command that runs the model.
const Command = "smart-search-helper"

// Requests to the helper are a kind, the length of the data and the data.
// Answers have a status instead of the kind.
const (
	KindImage byte = 'i'
	KindText  byte = 't'

	StatusOK     byte = 0
	StatusFailed byte = 1

	maxMessage = 64 << 20
)

const (
	helperIdle    = 5 * time.Minute
	helperTimeout = 2 * time.Minute
)

// ErrUnreadable means the model runs, but cannot use this input.
var ErrUnreadable = errors.New("unreadable input")

// Helper runs the model in a process of its own: a crash cannot take the server
// along, and its memory is free again after a few idle minutes.
type Helper struct {
	start func() *exec.Cmd
	turn  chan struct{} // held while the process is used or changed
	cmd   *exec.Cmd
	in    io.WriteCloser
	out   *bufio.Reader
	log   *tail
	idle  *time.Timer
	after time.Duration
}

// NewHelper runs the given gooru program with the model in dir.
func NewHelper(program, dir string) *Helper {
	return newHelper(func() *exec.Cmd {
		cmd := exec.Command(program, Command, dir)
		// Nothing of the server's is its business, least of all the keys.
		for _, v := range os.Environ() {
			if !strings.HasPrefix(v, "GOORU_") {
				cmd.Env = append(cmd.Env, v)
			}
		}
		return cmd
	}, helperIdle)
}

func newHelper(start func() *exec.Cmd, after time.Duration) *Helper {
	return &Helper{start: start, turn: make(chan struct{}, 1), after: after}
}

// Image returns the vector of a JPEG or PNG image.
func (h *Helper) Image(ctx context.Context, data []byte) ([]float32, error) {
	return h.ask(ctx, KindImage, data)
}

// Text returns the vector of a description.
func (h *Helper) Text(ctx context.Context, text string) ([]float32, error) {
	return h.ask(ctx, KindText, []byte(text))
}

func (h *Helper) ask(ctx context.Context, kind byte, data []byte) ([]float32, error) {
	select {
	case h.turn <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-h.turn }()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if h.cmd == nil {
		if err := h.launch(); err != nil {
			return nil, fmt.Errorf("start the smart search helper: %w", err)
		}
	}
	h.idle.Stop()
	process := h.cmd.Process
	watchdog := time.AfterFunc(helperTimeout, func() { _ = process.Kill() })
	status, answer, err := h.exchange(kind, data)
	watchdog.Stop()
	if err != nil {
		h.stop()
		return nil, fmt.Errorf("smart search helper stopped: %w: %s", err, h.log)
	}
	h.idle.Reset(h.after)
	if status != StatusOK {
		return nil, fmt.Errorf("%w: %s", ErrUnreadable, answer)
	}
	if len(answer) != 4*VectorLen {
		return nil, fmt.Errorf("smart search helper sent %d bytes", len(answer))
	}
	vector := make([]float32, VectorLen)
	for i := range vector {
		vector[i] = math.Float32frombits(binary.LittleEndian.Uint32(answer[4*i:]))
	}
	return vector, nil
}

func (h *Helper) exchange(kind byte, data []byte) (byte, []byte, error) {
	if err := WriteMessage(h.in, kind, data); err != nil {
		return 0, nil, err
	}
	return ReadMessage(h.out)
}

func (h *Helper) launch() error {
	cmd := h.start()
	h.log = &tail{}
	cmd.Stderr = h.log
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	h.cmd, h.in, h.out = cmd, in, bufio.NewReader(out)
	h.idle = time.AfterFunc(h.after, func() {
		// Whoever has the turn is using the helper and sets the timer again.
		select {
		case h.turn <- struct{}{}:
			if h.cmd == cmd {
				h.stop()
			}
			<-h.turn
		default:
		}
	})
	return nil
}

func (h *Helper) stop() {
	h.idle.Stop()
	_ = h.in.Close()
	_ = h.cmd.Process.Kill()
	_ = h.cmd.Wait()
	h.cmd = nil
}

// Stop ends the helper. The next question starts it again.
func (h *Helper) Stop() {
	h.turn <- struct{}{}
	if h.cmd != nil {
		h.stop()
	}
	<-h.turn
}

func WriteMessage(w io.Writer, kind byte, data []byte) error {
	head := binary.LittleEndian.AppendUint32([]byte{kind}, uint32(len(data)))
	_, err := w.Write(append(head, data...))
	return err
}

func ReadMessage(r io.Reader) (byte, []byte, error) {
	var head [5]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return 0, nil, err
	}
	size := binary.LittleEndian.Uint32(head[1:])
	if size > maxMessage {
		return 0, nil, errors.New("message is too large")
	}
	data := make([]byte, size)
	_, err := io.ReadFull(r, data)
	return head[0], data, err
}

// tail keeps the end of what the helper prints, for the error message.
type tail struct {
	mu   sync.Mutex
	data []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.data = append(t.data, p...)
	t.data = t.data[max(0, len(t.data)-2000):]
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.data))
}
