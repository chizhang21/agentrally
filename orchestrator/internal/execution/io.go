package execution

import (
	"context"
	"io"
	"net/http"
	"time"
)

// BoundIO interrupts blocked reads/writes when a stream loses its lease. Deadlines
// also bound slow peers; cancellation alone cannot interrupt a blocked Write.
func BoundIO(w http.ResponseWriter, r *http.Request) (http.ResponseWriter, *http.Request, func()) {
	ctx, cancel := context.WithTimeout(r.Context(), 300*time.Second)
	deadline, _ := ctx.Deadline()
	controller := http.NewResponseController(w)
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		select {
		case <-ctx.Done():
			_ = controller.SetReadDeadline(time.Now())
			_ = controller.SetWriteDeadline(time.Now())
		case <-done:
		}
	}()
	r = r.WithContext(ctx)
	if r.Body != nil {
		r.Body = &idleReader{r.Body, controller, deadline}
	}
	return &idleWriter{w, controller, deadline}, r, func() {
		close(done)
		<-stopped
		cancel()
		_ = controller.SetReadDeadline(time.Time{})
		_ = controller.SetWriteDeadline(time.Time{})
	}
}

type idleReader struct {
	io.ReadCloser
	controller *http.ResponseController
	deadline   time.Time
}

func (r *idleReader) Read(p []byte) (int, error) {
	_ = r.controller.SetReadDeadline(earlier(r.deadline, time.Now().Add(60*time.Second)))
	return r.ReadCloser.Read(p)
}

type idleWriter struct {
	http.ResponseWriter
	controller *http.ResponseController
	deadline   time.Time
}

func (w *idleWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *idleWriter) Write(p []byte) (int, error) {
	_ = w.controller.SetWriteDeadline(earlier(w.deadline, time.Now().Add(60*time.Second)))
	return w.ResponseWriter.Write(p)
}
func (w *idleWriter) Flush() { _ = w.controller.Flush() }
func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
