// Command serve is a local web server for the browser tests. It supports range
// requests, which partial loading needs.
//
//	go run ./internal/serve web
package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
)

func main() {
	dir := "."
	if len(os.Args) > 1 {
		dir = os.Args[1]
	}
	fmt.Println("http://127.0.0.1:8080/")
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", http.FileServer(http.Dir(dir))))
}
