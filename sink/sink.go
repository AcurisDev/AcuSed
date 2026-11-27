// Package sink는 엔진 출력(이벤트를 어디로 보낼지) 구현을 모은 곳이다.
//
//   - Console: 사람이 읽는 한 줄 로그(class_event·severity_change·asr_result, verbose면 프레임마다)
//   - JSONL:   모든 메시지를 한 줄 JSON으로 파일에
//   - web:     브라우저 실시간 모니터(sink/web)
//   - zmq:     발화 구간 알림을 ZeroMQ PUSH로(sink/zmq, -tags zmq)
//
// SEIREN처럼 엔진을 import하는 쪽은 acused.Options.OnEvent에 자기 처리 함수를 바로 넣으면 된다.
package sink

import (
	"bufio"
	"encoding/json"
	"io"
	"log"
	"os"

	"github.com/acurisdev/acused"
	"github.com/acurisdev/acused/internal/app"
)

// Fanout은 여러 출력 함수를 하나로 묶는다(nil은 건너뛴다). 전부 nil이면 nil.
func Fanout(fns ...func(acused.Message)) func(acused.Message) {
	var out []func(acused.Message)
	for _, f := range fns {
		if f != nil {
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return func(m acused.Message) {
		for _, f := range out {
			f(m)
		}
	}
}

// ConsoleLine은 메시지를 콘솔 한 줄로 만든다. show=false면 출력하지 않을 종류다
// (yamnet_scores·severity_status는 verbose일 때만, GD-066/067).
func ConsoleLine(m acused.Message, verbose bool) (line string, show bool) {
	return app.FormatEventLine(m, verbose)
}

// Console은 log 패키지로 이벤트를 찍는 출력이다.
func Console(verbose bool) func(acused.Message) {
	return func(m acused.Message) {
		if line, show := app.FormatEventLine(m, verbose); show {
			log.Print(line)
		}
	}
}

// JSONL은 모든 메시지를 path에 한 줄 JSON으로 쓴다. 반환한 Closer로 버퍼를 비우고 닫는다.
func JSONL(path string) (func(acused.Message), io.Closer, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, nil, err
	}
	bw := bufio.NewWriter(f)
	enc := json.NewEncoder(bw)
	return func(m acused.Message) { _ = enc.Encode(m) }, jsonlCloser{f, bw}, nil
}

type jsonlCloser struct {
	f  *os.File
	bw *bufio.Writer
}

func (c jsonlCloser) Close() error {
	ferr := c.bw.Flush()
	if err := c.f.Close(); ferr == nil {
		ferr = err
	}
	return ferr
}
