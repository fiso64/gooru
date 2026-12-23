package smartsearch

import (
	"math"
	"runtime"
	"sync"
)

// Quantize shrinks a vector to one byte per number. Only its direction matters,
// so the scale is not kept.
func Quantize(v []float32) []byte {
	var top float32
	for _, x := range v {
		top = max(top, float32(math.Abs(float64(x))))
	}
	out := make([]byte, len(v))
	if top == 0 {
		return out
	}
	for i, x := range v {
		out[i] = byte(int8(math.Round(float64(x / top * 127))))
	}
	return out
}

// Index holds the vectors of a library in memory.
type Index struct {
	mu     sync.RWMutex
	lastID int64
	at     map[string]int
	data   []int8
	norms  []float32
}

// Refresh adds what read finds after the given id. A content that comes again
// replaces its former vector.
func (x *Index) Refresh(read func(after int64, add func(id int64, hash string, vector []byte)) error) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.at == nil {
		x.at = map[string]int{}
	}
	return read(x.lastID, func(id int64, hash string, vector []byte) {
		x.lastID = id
		if len(vector) != VectorLen {
			return
		}
		i, ok := x.at[hash]
		if !ok {
			i = len(x.norms)
			x.at[hash] = i
			x.data = append(x.data, make([]int8, VectorLen)...)
			x.norms = append(x.norms, 0)
		}
		row := x.data[i*VectorLen : (i+1)*VectorLen]
		for j, b := range vector {
			row[j] = int8(b)
		}
		x.norms[i] = norm(row)
	})
}

// Clear forgets all vectors.
func (x *Index) Clear() {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.lastID, x.at, x.data, x.norms = 0, nil, nil, nil
}

// Vector returns the stored vector of a content.
func (x *Index) Vector(hash string) ([]byte, bool) {
	x.mu.RLock()
	defer x.mu.RUnlock()
	i, ok := x.at[hash]
	if !ok {
		return nil, false
	}
	out := make([]byte, VectorLen)
	for j, v := range x.data[i*VectorLen : (i+1)*VectorLen] {
		out[j] = byte(v)
	}
	return out, true
}

// Scores compares a vector with all others. The returned function gives the
// similarity of a content, and false if the index does not have it.
func (x *Index) Scores(vector []byte) func(hash string) (float32, bool) {
	query := make([]int8, len(vector))
	for i, b := range vector {
		query[i] = int8(b)
	}
	x.mu.RLock()
	defer x.mu.RUnlock()
	scores := make([]float32, len(x.norms))
	scale := norm(query)
	workers := min(runtime.GOMAXPROCS(0), 1+len(scores)/4096)
	var wait sync.WaitGroup
	for w := range workers {
		wait.Go(func() {
			for i := len(scores) * w / workers; i < len(scores)*(w+1)/workers; i++ {
				if d := scale * x.norms[i]; d > 0 {
					scores[i] = float32(dot(query, x.data[i*VectorLen:(i+1)*VectorLen])) / d
				}
			}
		})
	}
	wait.Wait()
	return func(hash string) (float32, bool) {
		x.mu.RLock()
		i, ok := x.at[hash]
		x.mu.RUnlock()
		if !ok || i >= len(scores) {
			return 0, false
		}
		return scores[i], true
	}
}

func norm(v []int8) float32 { return float32(math.Sqrt(float64(dot(v, v)))) }

func dot(a, b []int8) int32 {
	b = b[:len(a)]
	var s0, s1, s2, s3 int32
	for i := 0; i+3 < len(a); i += 4 {
		s0 += int32(a[i]) * int32(b[i])
		s1 += int32(a[i+1]) * int32(b[i+1])
		s2 += int32(a[i+2]) * int32(b[i+2])
		s3 += int32(a[i+3]) * int32(b[i+3])
	}
	return s0 + s1 + s2 + s3
}
