package execution

import (
	"errors"
	"io"
)

// LimitResponse never forwards a byte past the cap. An oversized streaming body
// fails the transport; the proxy must abort instead of appending another format.
func LimitResponse(body io.ReadCloser, max int64) io.ReadCloser {
	return &limitedResponse{ReadCloser: body, left: max}
}

type limitedResponse struct {
	io.ReadCloser
	left int64
}

func (r *limitedResponse) Read(p []byte) (int, error) {
	if r.left == 0 {
		var extra [1]byte
		n, err := r.ReadCloser.Read(extra[:])
		if n > 0 {
			return 0, errors.New("execution response limit exceeded")
		}
		return 0, err
	}
	if int64(len(p)) > r.left {
		p = p[:r.left]
	}
	n, err := r.ReadCloser.Read(p)
	r.left -= int64(n)
	return n, err
}
