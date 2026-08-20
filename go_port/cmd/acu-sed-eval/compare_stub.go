//go:build !onnx

package main

import "fmt"

// runCompare(stub): compare는 실제 YAMNet+헤드 추론이 필요해 -tags onnx에서만 동작한다.
func runCompare(args []string) error {
	return fmt.Errorf("compare는 -tags onnx 빌드에서만 지원한다 (CGO_ENABLED=1 go run -tags onnx ...)")
}
