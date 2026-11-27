package audio

import "testing"

// 소프트웨어 게인(--mic-gain)은 적응 후 곱하고 [-1,1]로 자르며, 1/0이면 그대로 둔다.
func TestCaptureCoreGain(t *testing.T) {
	cfg := CaptureConfig{CaptureRateHz: EngineSampleRate, Channels: 1, Dtype: "float32", BlockSize: 4}
	for _, c := range []struct {
		gain float64
		want []float32
	}{
		{0, []float32{0.1, -0.2, 0.6, -0.7}},
		{1, []float32{0.1, -0.2, 0.6, -0.7}},
		{2, []float32{0.2, -0.4, 1, -1}},
	} {
		cfg.Gain = c.gain
		core := newCaptureCore(cfg)
		in := []float32{0.1, -0.2, 0.6, -0.7}
		var got []float32
		core.feedFloat32(in, func(pcm []float32, _ float64) { got = append(got, pcm...) })
		for i := range c.want {
			if d := got[i] - c.want[i]; d > 1e-6 || d < -1e-6 {
				t.Fatalf("gain %v: got %v want %v", c.gain, got, c.want)
			}
		}
		if in[2] != 0.6 {
			t.Fatalf("gain %v modified the device buffer: %v", c.gain, in)
		}
	}
}
