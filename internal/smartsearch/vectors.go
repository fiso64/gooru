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
	mean   []float32 // of all vectors at length 1; nil if it is not known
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
		x.mean = nil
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
	x.lastID, x.at, x.data, x.norms, x.mean = 0, nil, nil, nil, nil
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
	scale := norm(query)
	return x.each(func(row []int8, length float32) float32 {
		if d := scale * length; d > 0 {
			return float32(dot(query, row)) / d
		}
		return 0
	})
}

// SimilarTo compares what some contents have in common with all others. All
// pictures share a large part of their vectors, which is left out: it says
// nothing about these. It is false if the index has none of the contents.
func (x *Index) SimilarTo(hashes []string) (func(hash string) (float32, bool), bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.mean == nil {
		x.mean = make([]float32, VectorLen)
		for i := range x.norms {
			x.addUnit(x.mean, i, 1/float32(len(x.norms)))
		}
	}
	mean := x.mean
	sum := make([]float32, VectorLen)
	found := false
	for _, hash := range hashes {
		i, ok := x.at[hash]
		if !ok {
			continue
		}
		found = true
		own := make([]float32, VectorLen)
		x.addUnit(own, i, 1)
		for j := range own {
			own[j] -= mean[j]
		}
		if length := length(own); length > 0 {
			for j := range own {
				sum[j] += own[j] / length
			}
		}
	}
	if !found {
		return nil, false
	}
	// The rows are not centered. (x-mean)*sum and the length of x-mean both
	// follow from products with whole numbers, which are fast.
	sumLength, meanLength := length(sum), length(mean)
	sumRow, meanRow := quantized(sum), quantized(mean)
	sumNorm, meanNorm := norm(sumRow), norm(meanRow)
	var shift float32
	for j := range mean {
		shift += mean[j] * sum[j]
	}
	if sumLength == 0 {
		return x.each(func([]int8, float32) float32 { return 0 }), true
	}
	shift /= sumLength
	return x.each(func(row []int8, length float32) float32 {
		if length == 0 {
			return 0
		}
		along := float32(dot(row, sumRow))/(length*sumNorm) - shift
		var common float32
		if meanNorm > 0 {
			common = float32(dot(row, meanRow)) / (length * meanNorm) * meanLength
		}
		return along / float32(math.Sqrt(float64(max(1-2*common+meanLength*meanLength, 1e-6))))
	}), true
}

// addUnit adds the vector in a row to a sum, at the given length.
func (x *Index) addUnit(sum []float32, i int, scale float32) {
	if x.norms[i] == 0 {
		return
	}
	scale /= x.norms[i]
	for j, v := range x.data[i*VectorLen : (i+1)*VectorLen] {
		sum[j] += float32(v) * scale
	}
}

func length(v []float32) float32 {
	var sum float32
	for _, n := range v {
		sum += n * n
	}
	return float32(math.Sqrt(float64(sum)))
}

func quantized(v []float32) []int8 {
	out := make([]int8, len(v))
	for i, b := range Quantize(v) {
		out[i] = int8(b)
	}
	return out
}

// each scores all rows. The caller holds the lock.
func (x *Index) each(score func(row []int8, length float32) float32) func(hash string) (float32, bool) {
	scores := make([]float32, len(x.norms))
	workers := min(runtime.GOMAXPROCS(0), 1+len(scores)/4096)
	var wait sync.WaitGroup
	for w := range workers {
		wait.Go(func() {
			for i := len(scores) * w / workers; i < len(scores)*(w+1)/workers; i++ {
				scores[i] = score(x.data[i*VectorLen:(i+1)*VectorLen], x.norms[i])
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
