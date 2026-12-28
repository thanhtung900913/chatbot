package request

import (
	"encoding/json"
	"io"
	"net/http"
)

const defaultMaxBodyBytes = 1 << 20 // 1 MiB

// DecodeStrictJSON decodes a single JSON object with unknown fields rejected
// and a 1 MiB request body cap.
func DecodeStrictJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, defaultMaxBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(dst); err != nil {
		return false
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return false
	}
	return true
}
