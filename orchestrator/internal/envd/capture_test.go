package envd

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"

	fs "agentrally/orchestrator/internal/envdpb/filesystem"
	ps "agentrally/orchestrator/internal/envdpb/process"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func requestMessage(path string) proto.Message {
	switch path {
	case "/process.Process/Start":
		return &ps.StartRequest{}
	case "/process.Process/Connect":
		return &ps.ConnectRequest{}
	case "/process.Process/List":
		return &ps.ListRequest{}
	case "/process.Process/SendInput":
		return &ps.SendInputRequest{}
	case "/process.Process/SendSignal":
		return &ps.SendSignalRequest{}
	case "/process.Process/CloseStdin":
		return &ps.CloseStdinRequest{}
	case "/filesystem.Filesystem/Stat":
		return &fs.StatRequest{}
	case "/filesystem.Filesystem/MakeDir":
		return &fs.MakeDirRequest{}
	case "/filesystem.Filesystem/Move":
		return &fs.MoveRequest{}
	case "/filesystem.Filesystem/ListDir":
		return &fs.ListDirRequest{}
	case "/filesystem.Filesystem/Remove":
		return &fs.RemoveRequest{}
	}
	return nil
}
func captureBody(path, contentType string, data []byte) any {
	if strings.Contains(contentType, "multipart/form-data") {
		_, params, _ := mime.ParseMediaType(contentType)
		parts := []any{}
		reader := multipart.NewReader(bytes.NewReader(data), params["boundary"])
		for {
			part, err := reader.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				return "invalid-multipart"
			}
			_, params, _ := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
			data, _ := io.ReadAll(part)
			parts = append(parts, map[string]any{"field": part.FormName(), "filename": params["filename"], "base64": base64.StdEncoding.EncodeToString(data)})
		}
		return parts
	}
	if strings.Contains(contentType, "connect+") && len(data) >= 5 {
		n := int(binary.BigEndian.Uint32(data[1:5]))
		if n <= len(data)-5 {
			data = data[5 : 5+n]
		}
	}
	if json.Valid(data) {
		var v any
		_ = json.Unmarshal(data, &v)
		return v
	}
	if msg := requestMessage(path); msg != nil {
		if err := proto.Unmarshal(data, msg); err == nil {
			raw, _ := protojson.Marshal(msg)
			var v any
			_ = json.Unmarshal(raw, &v)
			return v
		}
	}
	if len(data) > 0 {
		return map[string]any{"base64": base64.StdEncoding.EncodeToString(data)}
	}
	return nil
}

type captureWriter struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (w *captureWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}
func (w *captureWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	if w.body.Len()+len(data) < 1<<20 {
		_, _ = w.body.Write(data)
	}
	return w.ResponseWriter.Write(data)
}
func (w *captureWriter) Flush() {
	if w.status == 0 {
		w.status = 200
	}
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}
func (w *captureWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func normalized(v any, home string) any {
	switch value := v.(type) {
	case map[string]string:
		out := map[string]any{}
		for k, v := range value {
			out[k] = normalized(v, home)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, v := range value {
			// The same empty directory reports different sizes on tmpfs and
			// disk. Keep regular file lengths in the wire contract.
			if k == "size" && value["type"] == "FILE_TYPE_DIRECTORY" {
				out[k] = "<directory-size>"
				continue
			}
			switch k {
			case "pid":
				out[k] = "<pid>"
			case "owner", "group":
				out[k] = "<identity>"
			case "startedAt", "endAt", "modifiedTime":
				out[k] = "<timestamp>"
			default:
				out[k] = normalized(v, home)
			}
		}
		return out
	case []any:
		out := []any{}
		for _, v := range value {
			out = append(out, normalized(v, home))
		}
		return out
	case string:
		if strings.Contains(value, "multipart/form-data;") {
			return "multipart/form-data; boundary=<boundary>"
		}
		return strings.ReplaceAll(value, home, "<home>")
	}
	return v
}
func responseCapture(path string, w *captureWriter) any {
	contentType := w.Header().Get("Content-Type")
	out := map[string]any{"status": w.status, "contentType": contentType}
	data := w.body.Bytes()
	if w.Header().Get("Content-Encoding") == "gzip" {
		reader, err := gzip.NewReader(bytes.NewReader(data))
		if err == nil {
			data, _ = io.ReadAll(reader)
			_ = reader.Close()
		}
	}
	if strings.Contains(contentType, "connect+") && len(data) >= 5 {
		n := int(binary.BigEndian.Uint32(data[1:5]))
		if n <= len(data)-5 {
			frame := data[5 : 5+n]
			if json.Valid(frame) {
				var v any
				_ = json.Unmarshal(frame, &v)
				out["firstFrame"] = v
			} else {
				var msg proto.Message
				if path == "/process.Process/Start" {
					msg = &ps.StartResponse{}
				} else if path == "/process.Process/Connect" {
					msg = &ps.ConnectResponse{}
				}
				if msg != nil && proto.Unmarshal(frame, msg) == nil {
					raw, _ := protojson.Marshal(msg)
					var v any
					_ = json.Unmarshal(raw, &v)
					out["firstFrame"] = v
				}
			}
		}
		out["framing"] = "standard-connect-server-stream"
	} else if json.Valid(data) {
		var v any
		_ = json.Unmarshal(data, &v)
		out["body"] = v
	} else if strings.Contains(contentType, "application/proto") {
		msg := responseMessage(path)
		if msg != nil && proto.Unmarshal(data, msg) == nil {
			raw, _ := protojson.Marshal(msg)
			var value any
			_ = json.Unmarshal(raw, &value)
			out["body"] = value
		}
	} else if len(data) > 0 {
		out["base64"] = base64.StdEncoding.EncodeToString(data)
	}
	if w.status == 0 {
		out["status"] = 200
	}
	return out
}
func canonicalCaptures(captures []map[string]any, home string) ([]byte, error) {
	entries := []json.RawMessage{}
	for _, v := range captures {
		data, err := json.Marshal(normalized(v, home))
		if err != nil {
			return nil, err
		}
		entries = append(entries, data)
	}
	// Background attachment cancellation may finish captures in a different order.
	sortCaptures(entries)
	data, err := json.MarshalIndent(entries, "", "  ")
	return append(data, '\n'), err
}
func sortCaptures(v []json.RawMessage) {
	for i := 1; i < len(v); i++ {
		for j := i; j > 0 && bytes.Compare(v[j], v[j-1]) < 0; j-- {
			v[j], v[j-1] = v[j-1], v[j]
		}
	}
}

func responseMessage(path string) proto.Message {
	switch path {
	case "/process.Process/List":
		return &ps.ListResponse{}
	case "/process.Process/SendInput":
		return &ps.SendInputResponse{}
	case "/process.Process/SendSignal":
		return &ps.SendSignalResponse{}
	case "/process.Process/CloseStdin":
		return &ps.CloseStdinResponse{}
	case "/filesystem.Filesystem/Stat":
		return &fs.StatResponse{}
	case "/filesystem.Filesystem/MakeDir":
		return &fs.MakeDirResponse{}
	case "/filesystem.Filesystem/Move":
		return &fs.MoveResponse{}
	case "/filesystem.Filesystem/ListDir":
		return &fs.ListDirResponse{}
	case "/filesystem.Filesystem/Remove":
		return &fs.RemoveResponse{}
	}
	return nil
}
