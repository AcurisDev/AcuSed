//go:build !unix

package web

import "time"

func processCPUTime() time.Duration          { return 0 }
func residentMB() (float64, bool)            { return 0, true }
func systemCPUTicks() (uint64, uint64, bool) { return 0, 0, false }
