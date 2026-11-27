package segment

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/acurisdev/acused/internal/audio"
	"github.com/acurisdev/acused/internal/msg"
)

// ErrNoAudioAvailable은 요청 구간이 링에 (더 이상) 없어 세그먼트를 저장하지 못했음을 뜻한다.
// 완전히 과거로 덮여쓰였거나(교집합 없음) 링이 비었을 때다. 스테이지는 이를 AUDIO_ERROR로 관측한다.
var ErrNoAudioAvailable = errors.New("segment: requested range not available in ring buffer")

// Extract는 segment_cmd 한 건을 처리한다: (선택적 미래 대기 →) RingBuffer 추출 → 원자적 WAV 저장 →
// SegmentFile 반환. 오디오는 RingBuffer로만 읽는다(큐 금지). ctx 취소는 미래 대기에서 즉시 존중된다.
//
// 경계 정책(GD-034): AllowPartial=true면 available과의 교집합만 저장하고, 교집합이 비면
// ErrNoAudioAvailable. EndTs가 미래면 MaxFutureWaitSeconds까지만 채워 기다린 뒤 available로 clamp.
func Extract(ctx context.Context, cmd msg.SegmentCmd, rb *audio.RingBuffer, cfg Config) (SegmentFile, error) {
	sr := cfg.SampleRateHz
	if sr <= 0 {
		return SegmentFile{}, fmt.Errorf("segment: invalid sample rate %d", sr)
	}

	// (C-2) EndTs가 아직 미래면 bounded 대기 후 clamp(무한 대기 금지, ctx 취소 즉시 존중).
	if cfg.MaxFutureWaitSeconds > 0 {
		waitForNewest(ctx, rb, cmd.EndTs, cfg)
	}

	// (C-1) 교집합만 저장(AllowPartial). 완전히 과거/빈 구간이면 저장 스킵.
	samples, ok := rb.ReadRange(cmd.StartTs, cmd.EndTs, cfg.AllowPartial)
	if !ok || len(samples) == 0 {
		return SegmentFile{}, ErrNoAudioAvailable
	}

	// 효과 경계는 실제로 저장한 오디오 기준(정직): 저부는 available oldest로 clamp,
	// 길이는 반환 프레임 수에서 유도. 상단 clamp(EndTs>newest)는 프레임 수 감소로 자연 반영된다.
	effStart := cmd.StartTs
	if oldest, _, avail := rb.AvailableWindow(); avail && oldest > effStart {
		effStart = oldest
	}
	dur := float64(len(samples)) / float64(sr)
	effEnd := effStart + dur

	path, err := writeSegmentFile(samples, effStart, effEnd, cfg)
	if err != nil {
		return SegmentFile{}, err
	}
	return SegmentFile{Path: path, StartTs: effStart, EndTs: effEnd, DurationS: dur, Reason: cmd.Reason}, nil
}

// waitForNewest는 링의 newest available ts가 targetEnd 이상이 되길 최대 MaxFutureWaitSeconds 동안
// 폴링하며 기다린다. 이미 충분하거나 데드라인 도과·ctx 취소 시 즉시 반환(clamp는 호출자 몫).
func waitForNewest(ctx context.Context, rb *audio.RingBuffer, targetEnd float64, cfg Config) {
	if _, newest, ok := rb.AvailableWindow(); ok && newest >= targetEnd {
		return
	}
	poll := time.Duration(cfg.FuturePollSeconds * float64(time.Second))
	if poll <= 0 {
		poll = time.Millisecond
	}
	deadline := time.Now().Add(time.Duration(cfg.MaxFutureWaitSeconds * float64(time.Second)))
	for {
		if _, newest, ok := rb.AvailableWindow(); ok && newest >= targetEnd {
			return
		}
		if !time.Now().Before(deadline) {
			return
		}
		t := time.NewTimer(poll)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// writeSegmentFile은 samples를 .tmp로 write→(fsync)→rename해 원자적으로 <prefix>_<startMs>_<endMs>.wav로
// 저장하고 최종 경로를 반환한다(GD-036). 동일 경계 충돌 시 카운터 접미사로 회피한다.
func writeSegmentFile(samples []float32, effStart, effEnd float64, cfg Config) (string, error) {
	if cfg.OutputDir != "" {
		if err := os.MkdirAll(cfg.OutputDir, 0o755); err != nil {
			return "", fmt.Errorf("segment: mkdir output dir: %w", err)
		}
	}
	startMs := int64(math.Round(effStart * 1000))
	endMs := int64(math.Round(effEnd * 1000))
	path := uniquePath(cfg.OutputDir, fmt.Sprintf("%s_%09d_%09d", cfg.FilePrefix, startMs, endMs))

	data := audio.EncodeWAVMono(samples, cfg.SampleRateHz)
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return "", fmt.Errorf("segment: create tmp: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return "", fmt.Errorf("segment: write tmp: %w", err)
	}
	if cfg.FsyncBeforeRename {
		if err := f.Sync(); err != nil {
			f.Close()
			os.Remove(tmp)
			return "", fmt.Errorf("segment: fsync tmp: %w", err)
		}
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("segment: close tmp: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("segment: rename: %w", err)
	}
	return path, nil
}

// uniquePath는 <dir>/<base>.wav를 반환하되 이미 존재하면 _1, _2 … 접미사로 충돌을 피한다.
func uniquePath(dir, base string) string {
	path := filepath.Join(dir, base+".wav")
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return path
	}
	for n := 1; ; n++ {
		cand := filepath.Join(dir, fmt.Sprintf("%s_%d.wav", base, n))
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
}
