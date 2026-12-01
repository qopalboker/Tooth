package runtime

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestServeShutsDownAfterRequest(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	started, release := make(chan struct{}), make(chan struct{})
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusNoContent)
	})}
	done := make(chan error, 1)
	go func() { done <- serve(ctx, server, listener, 3*time.Second) }()
	request := make(chan int, 1)
	go func() {
		client := http.Client{Timeout: 4 * time.Second}
		response, err := client.Get("http://" + listener.Addr().String())
		if err != nil {
			request <- 0
			return
		}
		defer response.Body.Close()
		request <- response.StatusCode
	}()

	select {
	case <-started:
	case <-time.After(4 * time.Second):
		close(release)
		t.Fatal("request did not start")
	}
	cancel()
	close(release)
	if status := <-request; status != http.StatusNoContent {
		t.Fatalf("in-flight request status=%d", status)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("process did not stop")
	}
}
