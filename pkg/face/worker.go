// Package face contains the private stdio protocol used by the Fily server and its inference subprocess.
package face

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
)

const Version = "yunet-2023mar+sface-2021dec-v1"
const DetectorFile = "face_detection_yunet_2023mar.onnx"
const RecognizerFile = "face_recognition_sface_2021dec.onnx"

type Detection struct {
	Left, Top, Right, Bottom int
	Score                    float32
	// Turn is the signed nose displacement along the eye axis, normalized by
	// eye separation. Older detections and degenerate landmarks have no estimate.
	Turn      *float32
	Vector    []float32
	Thumbnail []byte
}

type Request struct {
	ID       int
	Path     string
	Checksum []byte
}
type Result struct {
	ID      int
	Version string
	Faces   []Detection
	Error   string
}
type Engine interface {
	Detect(Request) ([]Detection, error)
	Close()
}

// WorkerCommand serves the private subprocess protocol before an executable starts its UI or HTTP service.
func WorkerCommand(args []string, in io.Reader, out, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: fily face-worker MODEL_DIRECTORY")
		return 2
	}
	if err := Worker(args[0], in, out); err != nil {
		_ = json.NewEncoder(out).Encode(Result{Version: Version, Error: err.Error()})
		return 1
	}
	return 0
}

func Worker(dir string, in io.Reader, out io.Writer) error {
	if err := InstallModels(context.Background(), dir); err != nil {
		return err
	}
	engine, err := newEngine(dir)
	if err != nil {
		return err
	}
	defer engine.Close()
	send := json.NewEncoder(out)
	if err = send.Encode(Result{Version: Version}); err != nil {
		return err
	}
	input := json.NewDecoder(in)
	for {
		var req Request
		if err = input.Decode(&req); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
		result := Result{ID: req.ID, Version: Version}
		result.Faces, err = engine.Detect(req)
		if err != nil {
			result.Error = err.Error()
		}
		if err = send.Encode(result); err != nil {
			return err
		}
	}
}

const UnavailableMessage = "此 Fily 构建未启用 OpenCV，请使用带 faceopencv 标记的 Fily 服务版本。"
