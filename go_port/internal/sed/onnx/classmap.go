package onnx

import (
	"encoding/csv"
	"io"
	"os"
)

// LoadClassMap은 yamnet_class_map.csv에서 display_name 목록을 로드한다.
// 대응: OnnxYamnetSedModel._load_class_map.
//   - path="" 또는 파일 없음 → (nil, nil) (Python 관용: class_{i} 폴백).
//   - 헤더 1줄 skip. 열 3개 이상이면 index 2(display_name), 아니면 index 0.
func LoadClassMap(path string) ([]string, error) {
	if path == "" {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil // 관용: 없으면 폴백
		}
		return nil, err
	}
	defer f.Close()

	r := csv.NewReader(f)
	r.FieldsPerRecord = -1 // 가변 열 허용

	// 헤더 skip.
	if _, err := r.Read(); err != nil {
		if err == io.EOF {
			return nil, nil
		}
		return nil, err
	}

	var names []string
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch {
		case len(row) >= 3:
			names = append(names, row[2])
		case len(row) >= 1:
			names = append(names, row[0])
		}
	}
	return names, nil
}
