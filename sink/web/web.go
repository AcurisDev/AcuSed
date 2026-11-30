// Package web은 브라우저 실시간 모니터(GD-083)를 엔진 출력에 붙인다.
// 모든 전달은 non-blocking(브라우저별 DROP_OLD)이라 엔진을 늦추지 않는다.
package web

import (
	"context"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/acurisdev/acused"
	iweb "github.com/acurisdev/acused/internal/web"
)

// Config는 모니터 설정이다.
type Config struct {
	Addr       string // 예: ":8080"
	Name       string // 머리글 장치 이름(빈 값이면 호스트 이름)
	Meta       string // 머리글 둘째 줄(빈 값이면 "On-device 분석 · AcuSed")
	ServeAudio bool   // 저장한 발화 구간 WAV를 화면에서 재생(기본 끔 — 개인정보)
	SegmentDir string // ServeAudio일 때 WAV를 읽을 곳(엔진 SegmentDir과 같아야 한다)
	// LiveAudio면 입력 원음(받은 그대로의 PCM)을 /audio로 흘리고 화면에 Play/Stop을 보인다(GD-101, 기본 끔 —
	// 마이크가 그대로 밖으로 나가는 경로). 원음은 OnRawAudio로 넣는다(acused.RawTapper를 구현한 입력만).
	LiveAudio bool
}

// Monitor는 실행 중인 모니터다.
type Monitor struct {
	hub      *iweb.Hub
	srv      *iweb.Server
	serveAud bool
	live     *iweb.LiveAudio // nil이면 원음 듣기 꺼짐
	stop     context.CancelFunc
}

// Start는 모니터 서버를 띄운다. ctx가 끝나면 자원 표시(CPU·메모리)도 멈춘다. 끝나면 Close.
func Start(ctx context.Context, c Config) (*Monitor, error) {
	name := c.Name
	if name == "" {
		if h, err := os.Hostname(); err == nil && h != "" {
			name = h
		} else {
			name = "SEIREN"
		}
	}
	meta := c.Meta
	if meta == "" {
		meta = "On-device 분석 · AcuSed"
	}
	hub := iweb.NewHub(name, meta)
	var live *iweb.LiveAudio
	if c.LiveAudio {
		live = iweb.NewLiveAudio()
		hub.SetLiveAudio(true)
	}
	srv := iweb.NewServer(hub, iweb.Config{Addr: c.Addr, ServeAudio: c.ServeAudio, SegmentDir: c.SegmentDir, Live: live})
	if err := srv.Start(); err != nil {
		return nil, fmt.Errorf("web: %w", err)
	}
	sctx, cancel := context.WithCancel(ctx)
	go iweb.RunStats(sctx, hub, 2*time.Second) // 머리글의 CPU · 메모리
	return &Monitor{hub: hub, srv: srv, serveAud: c.ServeAudio, live: live, stop: cancel}, nil
}

// LiveAudio는 원음 듣기가 켜졌는지다.
func (m *Monitor) LiveAudio() bool { return m.live != nil }

// OnRawAudio는 입력 원음 한 덩어리를 듣는 브라우저에 보낸다(acused.RawTapper.SetRawTap에 묶는다).
// 듣는 브라우저가 없으면 바로 돌아오고, 있으면 복사해 브라우저별 DROP_OLD 큐에 넣는다 — 블록하지 않는다.
func (m *Monitor) OnRawAudio(c acused.RawChunk) {
	if m.live != nil {
		m.live.Publish(c)
	}
}

// OnEvent는 엔진 이벤트를 화면으로 보낸다(acused.Options.OnEvent에 묶는다).
func (m *Monitor) OnEvent(msg acused.Message) { m.hub.Publish(msg) }

// OnSedScore는 음량 그래프용 값을 보낸다(acused.Options.OnSedScore).
func (m *Monitor) OnSedScore(sc acused.SedScore) { m.hub.Publish(iweb.NewAudioLevel(sc)) }

// OnAsrStatus는 음성 키워드 진행 상태를 보낸다(acused.Options.OnAsrStatus).
func (m *Monitor) OnAsrStatus(state string, segStart, segLatest float64) {
	m.hub.Publish(iweb.NewAsrStatus(state, segStart, segLatest))
}

// WrapNotifier는 발화 구간 알림을 화면에도 보내도록 inner를 감싼다.
func (m *Monitor) WrapNotifier(inner acused.Notifier) acused.Notifier {
	return iweb.NewSegmentNotifier(inner, m.hub, m.serveAud)
}

// URLs는 접속 주소다(":8080"처럼 모든 인터페이스면 이 기기의 IPv4마다 하나씩 + 127.0.0.1).
func (m *Monitor) URLs() []string {
	addr := m.srv.Addr()
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return []string{"http://" + addr + "/"}
	}
	if ip := net.ParseIP(host); host != "" && (ip == nil || !ip.IsUnspecified()) {
		return []string{"http://" + net.JoinHostPort(host, port) + "/"}
	}
	var out []string
	if ifaces, err := net.InterfaceAddrs(); err == nil {
		for _, a := range ifaces {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && !n.IP.IsLoopback() {
				out = append(out, "http://"+net.JoinHostPort(n.IP.String(), port)+"/")
			}
		}
	}
	return append(out, "http://"+net.JoinHostPort("127.0.0.1", port)+"/")
}

// Close는 서버를 멈춘다(최대 2초 graceful).
func (m *Monitor) Close() error {
	m.stop()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return m.srv.Shutdown(ctx)
}
