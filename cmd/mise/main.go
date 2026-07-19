package main

import (
	"log"
	"net/http"

	"mise/internal/server"
	"mise/internal/store"
)

func main() {
	st, err := store.Open("data/mise.db")
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.Close()

	srv := server.New(st)
	addr := ":8080"
	log.Printf("mise listening on http://localhost%s", addr)
	if err := http.ListenAndServe(addr, srv); err != nil {
		log.Fatal(err)
	}
}
