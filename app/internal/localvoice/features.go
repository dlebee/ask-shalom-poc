package localvoice

import "math"

// The sound features the voice models take: Kaldi's log-mel filterbank for the one that learns a
// voice, and a short-time Fourier transform, there and back, for the one that pulls it out.

const (
	fftLen = 512
	stHop  = 128
	stBins = fftLen/2 + 1
	mels   = 80
)

// fft works in place on fftLen points.
func fft(re, im []float64, inverse bool) {
	n := len(re)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		a := -2 * math.Pi / float64(size)
		if inverse {
			a = -a
		}
		wr, wi := math.Cos(a), math.Sin(a)
		for s := 0; s < n; s += size {
			cr, ci := 1.0, 0.0
			for k := s; k < s+size/2; k++ {
				m := k + size/2
				tr, ti := re[m]*cr-im[m]*ci, re[m]*ci+im[m]*cr
				re[m], im[m] = re[k]-tr, im[k]-ti
				re[k], im[k] = re[k]+tr, im[k]+ti
				cr, ci = cr*wr-ci*wi, cr*wi+ci*wr
			}
		}
	}
	if inverse {
		for i := range re {
			re[i] /= float64(n)
			im[i] /= float64(n)
		}
	}
}

// fbank is Kaldi's: 25 ms Hamming frames every 10 ms, 80 mel bins, the mean over time taken out.
func fbank(x []float32) (rows []float32, frames int) {
	const size, shift = 400, 160
	if len(x) < size {
		return nil, 0
	}
	frames = 1 + (len(x)-size)/shift
	bank := melBank()
	rows = make([]float32, frames*mels)
	re, im := make([]float64, fftLen), make([]float64, fftLen)
	for f := range frames {
		mean := 0.0
		for i := range size {
			re[i] = float64(x[f*shift+i]) * 32768
			mean += re[i]
		}
		mean /= size
		for i := range size {
			re[i] -= mean
		}
		for i := size - 1; i > 0; i-- {
			re[i] -= 0.97 * re[i-1]
		}
		re[0] -= 0.97 * re[0]
		for i := range size {
			re[i] *= 0.54 - 0.46*math.Cos(2*math.Pi*float64(i)/(size-1))
		}
		clear(re[size:])
		clear(im)
		fft(re, im, false)
		for m, b := range bank {
			sum := 0.0
			for i, w := range b.w {
				k := b.from + i
				sum += w * (re[k]*re[k] + im[k]*im[k])
			}
			rows[f*mels+m] = float32(math.Log(max(sum, 1.1920928955078125e-07)))
		}
	}
	for m := range mels {
		mean := 0.0
		for f := range frames {
			mean += float64(rows[f*mels+m])
		}
		mean /= float64(frames)
		for f := range frames {
			rows[f*mels+m] -= float32(mean)
		}
	}
	return rows, frames
}

type melBin struct {
	from int
	w    []float64
}

func melBank() []melBin {
	mel := func(hz float64) float64 { return 1127 * math.Log(1+hz/700) }
	low, high := mel(20), mel(Rate/2)
	step := (high - low) / (mels + 1)
	out := make([]melBin, mels)
	for m := range out {
		left := low + float64(m)*step
		b := melBin{from: -1}
		for k := range fftLen / 2 {
			x := mel(float64(k) * Rate / fftLen)
			if x <= left || x >= left+2*step {
				continue
			}
			if b.from < 0 {
				b.from = k
			}
			w := (x - left) / step
			if w > 1 {
				w = 2 - w
			}
			b.w = append(b.w, w)
		}
		out[m] = b
	}
	return out
}

func hann(i int) float64 { return 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/fftLen) }

// stft gives [real, imaginary][bin][frame], flat, for x with mirrored ends; frames is 1+len(x)/stHop.
func stft(x []float32) (s []float32, frames int) {
	frames = 1 + len(x)/stHop
	s = make([]float32, 2*stBins*frames)
	at := func(i int) float64 { // mirrored at both ends
		if i < 0 {
			i = -i
		}
		if i >= len(x) {
			i = 2*(len(x)-1) - i
		}
		return float64(x[i])
	}
	re, im := make([]float64, fftLen), make([]float64, fftLen)
	for f := range frames {
		for i := range fftLen {
			re[i], im[i] = at(f*stHop+i-fftLen/2)*hann(i), 0
		}
		fft(re, im, false)
		for k := range stBins {
			s[k*frames+f] = float32(re[k])
			s[(stBins+k)*frames+f] = float32(im[k])
		}
	}
	return s, frames
}

func istft(s []float32, frames, n int) []float32 {
	sum, weight := make([]float64, n+fftLen), make([]float64, n+fftLen)
	re, im := make([]float64, fftLen), make([]float64, fftLen)
	for f := range frames {
		for k := range stBins {
			re[k], im[k] = float64(s[k*frames+f]), float64(s[(stBins+k)*frames+f])
		}
		im[0], im[stBins-1] = 0, 0
		for k := stBins; k < fftLen; k++ {
			re[k], im[k] = re[fftLen-k], -im[fftLen-k]
		}
		fft(re, im, true)
		for i := range fftLen {
			if j := f*stHop + i; j < len(sum) {
				w := hann(i)
				sum[j] += re[i] * w
				weight[j] += w * w
			}
		}
	}
	out := make([]float32, n)
	for i := range out {
		out[i] = float32(sum[i+fftLen/2] / max(weight[i+fftLen/2], 1e-6))
	}
	return out
}
