package domain

import "math"

// PackWaveform encodes 5-bit amplitude values (0..31) into Telegram's standard LSB-first
// bit-packed waveform format used by documentAttributeAudio.waveform.
func PackWaveform(bars []uint8) []byte {
	if len(bars) == 0 {
		return nil
	}
	totalBits := len(bars) * 5
	out := make([]byte, (totalBits+7)/8)
	for i, raw := range bars {
		v := uint16(min(raw, 31))
		bitPos := i * 5
		byteIdx := bitPos / 8
		bitOffset := bitPos % 8
		out[byteIdx] |= byte(v << bitOffset)
		if bitOffset > 3 && byteIdx+1 < len(out) {
			out[byteIdx+1] |= byte(v >> (8 - bitOffset))
		}
	}
	return out
}

// UnpackWaveform decodes Telegram's 5-bit packed waveform bytes and resamples them
// into targetBars normalized floats in [0.10, 1.0] suitable for rendering smooth UI bars.
func UnpackWaveform(packed []byte, targetBars int) []float32 {
	if targetBars <= 0 {
		return nil
	}
	if len(packed) == 0 {
		return defaultVoiceWaveform(targetBars)
	}
	totalSamples := (len(packed) * 8) / 5
	if totalSamples == 0 {
		return defaultVoiceWaveform(targetBars)
	}
	raw := make([]float32, totalSamples)
	for i := 0; i < totalSamples; i++ {
		bitPos := i * 5
		byteIdx := bitPos / 8
		bitOffset := bitPos % 8
		var val uint16 = uint16(packed[byteIdx]) >> bitOffset
		if bitOffset > 3 && byteIdx+1 < len(packed) {
			val |= uint16(packed[byteIdx+1]) << (8 - bitOffset)
		}
		raw[i] = float32(val&0x1F) / 31.0
	}

	out := make([]float32, targetBars)
	if len(raw) == targetBars {
		for i, v := range raw {
			out[i] = clampBar(v)
		}
		return out
	}
	for i := 0; i < targetBars; i++ {
		start := i * len(raw) / targetBars
		end := (i + 1) * len(raw) / targetBars
		if end <= start {
			end = min(start+1, len(raw))
		}
		var maxV float32
		for j := start; j < end; j++ {
			if raw[j] > maxV {
				maxV = raw[j]
			}
		}
		out[i] = clampBar(maxV)
	}
	return out
}

// ComputeWaveformBars downsamples mono float32 PCM samples into numBars 5-bit peak amplitudes (0..31).
func ComputeWaveformBars(samples []float32, numBars int) []uint8 {
	if numBars <= 0 {
		numBars = 63
	}
	out := make([]uint8, numBars)
	if len(samples) == 0 {
		return out
	}
	peaks := make([]float64, numBars)
	var globalPeak float64
	for i := 0; i < numBars; i++ {
		start := i * len(samples) / numBars
		end := (i + 1) * len(samples) / numBars
		if end <= start {
			end = min(start+1, len(samples))
		}
		var sumSq float64
		var localMax float64
		count := end - start
		for j := start; j < end; j++ {
			v := math.Abs(float64(samples[j]))
			sumSq += v * v
			if v > localMax {
				localMax = v
			}
		}
		rms := 0.0
		if count > 0 {
			rms = math.Sqrt(sumSq / float64(count))
		}
		// Blend RMS and peak so speech syllables pop visibly without clipping flat.
		level := rms*0.7 + localMax*0.3
		peaks[i] = level
		if level > globalPeak {
			globalPeak = level
		}
	}
	if globalPeak < 1e-4 {
		globalPeak = 1e-4
	}
	for i, v := range peaks {
		norm := math.Pow(min(v/globalPeak, 1.0), 0.72)
		q := int(math.Round(norm * 31.0))
		if q < 1 && v > 1e-5 {
			q = 1
		}
		if q > 31 {
			q = 31
		}
		out[i] = uint8(q)
	}
	return out
}

func clampBar(v float32) float32 {
	if v < 0.12 {
		return 0.12
	}
	if v > 1.0 {
		return 1.0
	}
	return v
}

func defaultVoiceWaveform(n int) []float32 {
	out := make([]float32, n)
	for i := 0; i < n; i++ {
		t := float64(i) / float64(max(1, n-1))
		v := 0.25 + 0.55*math.Abs(math.Sin(t*math.Pi*4.5))*math.Sin(t*math.Pi)
		out[i] = clampBar(float32(v))
	}
	return out
}
