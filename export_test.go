package acused_test

import "github.com/acurisdev/acused/internal/audio"

func writeWAV(p string, s []float32) error { return audio.WriteWAVMono(p, s, 16000) }
