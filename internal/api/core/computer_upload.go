package core

import (
	"io"
	"net/http"
	"sync"
	"time"
)

// bridgedUploadIdle is the longest wait for the next bytes of a request body that goes to another computer.
const bridgedUploadIdle = 30 * time.Second

// idleReadBody moves the read deadline of the connection before each read. The local HTTP server limits the
// complete request, which cuts a large upload when the link to the other computer is slow.
type idleReadBody struct {
	io.ReadCloser
	controller *http.ResponseController
	idle       time.Duration

	mu       sync.Mutex
	finished bool
}

// bridgedUpload returns the body of a request to another computer. A server without a limit for the complete
// request, such as the unix socket server, keeps its body as it is.
func bridgedUpload(writer http.ResponseWriter, request *http.Request) io.ReadCloser {
	server, ok := request.Context().Value(http.ServerContextKey).(*http.Server)
	if !ok || server.ReadTimeout <= 0 || request.Body == nil || request.Body == http.NoBody {
		return request.Body
	}
	return &idleReadBody{
		ReadCloser: request.Body, controller: http.NewResponseController(writer), idle: bridgedUploadIdle,
	}
}

func (b *idleReadBody) Read(p []byte) (int, error) {
	b.extend()
	n, err := b.ReadCloser.Read(p)
	if err != nil {
		b.finish()
	}
	return n, err
}

func (b *idleReadBody) Close() error {
	b.finish()
	return b.ReadCloser.Close()
}

func (b *idleReadBody) extend() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.finished {
		return
	}
	// A connection without this control keeps the limit of the server.
	b.finished = b.controller.SetReadDeadline(time.Now().Add(b.idle)) != nil
}

// finish stops the changes to the deadline. After the last byte, net/http clears the deadline and reads the
// connection in the background to find a lost client. A later deadline would end a response that still streams.
func (b *idleReadBody) finish() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.finished = true
}
