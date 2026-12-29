package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

// main starts the entries service. HOST and PORT come from the
// environment so the verifier can bind an ephemeral loopback port
// (PORT=0) while the container image serves on 8080. The first stdout
// line always reports the bound address as "listening <addr>".
func main() {
	host := os.Getenv("HOST")
	if host == "" {
		host = "0.0.0.0"
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(host, port))
	if err != nil {
		log.Fatalf("listen %s:%s: %v", host, port, err)
	}
	fmt.Printf("listening %s\n", ln.Addr().String())
	srv := &http.Server{
		Handler:           newApp().routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	if err := srv.Serve(ln); err != nil {
		log.Fatalf("serve: %v", err)
	}
}
