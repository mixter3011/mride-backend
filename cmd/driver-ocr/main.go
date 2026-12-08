package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"mride-backend/internal/verification"
)

func main() {
	address := os.Getenv("DRIVER_OCR_LISTEN_ADDR")
	if address == "" {
		address = "127.0.0.1:8081"
	}
	server := &http.Server{
		Addr:              address,
		Handler:           verification.NewOCRSidecar(),
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      25 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    8 * 1024,
	}
	log.Fatal(server.ListenAndServe())
}
