//go:build foundationdev

package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"time"

	"bita.invalid/clinic/api/internal/platform"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"
)

const fixtureKey = "fixtures/nginx-upload.png"
const fixtureLimit = 50_000_000

func registerFoundation(router *chi.Mux, environment string, services *platform.Services) {
	if environment != "development" || services == nil {
		return
	}
	router.Get("/api/v1/_foundation/ws", fixtureSocket)
	router.Post("/api/v1/_foundation/upload", func(w http.ResponseWriter, r *http.Request) {
		storeFixture(w, r, services)
	})
	router.Get("/api/v1/_foundation/upload", func(w http.ResponseWriter, r *http.Request) {
		meta, err := services.S3.HeadObject(r.Context(), &s3.HeadObjectInput{
			Bucket: aws.String(services.Bucket()), Key: aws.String(fixtureKey),
		})
		if err != nil {
			http.Error(w, "fixture unavailable", http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]int64{"bytes": aws.ToInt64(meta.ContentLength)})
	})
}

func fixtureSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1024)
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	kind, data, err := conn.Read(ctx)
	if err != nil {
		return
	}
	if err := conn.Write(ctx, kind, data); err == nil {
		_ = conn.Close(websocket.StatusNormalClosure, "fixture complete")
	}
}

func storeFixture(w http.ResponseWriter, r *http.Request, services *platform.Services) {
	cache, err := os.CreateTemp("", "bita-upload-*")
	if err != nil {
		http.Error(w, "fixture staging unavailable", http.StatusInternalServerError)
		return
	}
	defer os.Remove(cache.Name())
	defer cache.Close()

	size, err := io.Copy(cache, http.MaxBytesReader(w, r.Body, fixtureLimit))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		http.Error(w, "fixture too large", http.StatusRequestEntityTooLarge)
		return
	}
	if err != nil {
		http.Error(w, "could not read fixture", http.StatusBadRequest)
		return
	}
	var prefix [512]byte
	n, err := cache.ReadAt(prefix[:], 0)
	if (err != nil && !errors.Is(err, io.EOF)) || http.DetectContentType(prefix[:n]) != "image/png" {
		http.Error(w, "fixture must be PNG", http.StatusUnsupportedMediaType)
		return
	}
	if _, err := cache.Seek(0, io.SeekStart); err != nil {
		http.Error(w, "fixture staging unavailable", http.StatusInternalServerError)
		return
	}
	_, err = services.S3.PutObject(r.Context(), &s3.PutObjectInput{
		Bucket: aws.String(services.Bucket()), Key: aws.String(fixtureKey),
		Body: cache, ContentLength: aws.Int64(size), ContentType: aws.String("image/png"),
	})
	if err != nil {
		http.Error(w, "fixture storage unavailable", http.StatusBadGateway)
		return
	}
	w.WriteHeader(http.StatusCreated)
}
