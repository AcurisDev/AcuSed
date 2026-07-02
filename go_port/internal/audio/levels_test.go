package audio

import (
	"math"
	"testing"
)

// ComputeLevels를 Python compute_audio_levels 값과 spot 대조(비트 재현 쉬운 입력 + tolerance).
func TestComputeLevelsParity(t *testing.T) {
	const eps = 1e-6
	approx := func(name string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > eps {
			t.Fatalf("%s: got=%.12g want=%.12g", name, got, want)
		}
	}

	// mono4 [0.5,-0.5,0.25,0.0]: peak 0.5, rms 0.375.
	l := ComputeLevels([]float32{0.5, -0.5, 0.25, 0.0}, 1)
	approx("mono4.peak", l.Peak, 0.5)
	approx("mono4.rms", l.Rms, 0.375)
	approx("mono4.peak_dbfs", l.PeakDbfs, -6.020599913262252)
	approx("mono4.rms_dbfs", l.RmsDbfs, -8.519374645422461)

	// zeros → dbfs floor.
	l = ComputeLevels([]float32{0, 0, 0}, 1)
	approx("zeros.peak", l.Peak, 0.0)
	approx("zeros.rms", l.Rms, 0.0)
	approx("zeros.peak_dbfs", l.PeakDbfs, -120.0)
	approx("zeros.rms_dbfs", l.RmsDbfs, -120.0)

	// peak1 [1.0,-0.25].
	l = ComputeLevels([]float32{1.0, -0.25}, 1)
	approx("peak1.peak", l.Peak, 1.0)
	approx("peak1.rms", l.Rms, 0.7288689613342285)
	approx("peak1.peak_dbfs", l.PeakDbfs, 8.686661818707667e-12)
	approx("peak1.rms_dbfs", l.RmsDbfs, -2.747010873541865)

	// stereo interleaved [[0.5,0.5],[0.2,-0.2]] → mono [0.5, 0.0].
	l = ComputeLevels([]float32{0.5, 0.5, 0.2, -0.2}, 2)
	approx("stereo.peak", l.Peak, 0.5)
	approx("stereo.rms", l.Rms, 0.3535533845424652)
	approx("stereo.rms_dbfs", l.RmsDbfs, -9.03090001854754)
}

func TestComputeLevelsEmpty(t *testing.T) {
	l := ComputeLevels(nil, 1)
	if l.Peak != 0 || l.Rms != 0 || l.PeakDbfs != -120.0 || l.RmsDbfs != -120.0 {
		t.Fatalf("empty = %+v, want {0,0,-120,-120}", l)
	}
	l = ComputeLevels([]float32{0.5}, 0) // channels<=0 방어
	if l.PeakDbfs != -120.0 {
		t.Fatalf("channels<=0 = %+v", l)
	}
}
