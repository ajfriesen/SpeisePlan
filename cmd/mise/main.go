package main

import (
	"log"
	"net/http"

	"mise/internal/server"
)

func main() {
	srv := server.New()
	addr := ":8080"
	log.Printf("mise listening on http://localhost%s", addr)
	if err := http.ListenAndServe(addr, srv); err != nil {
		log.Fatal(err)
	}
}
