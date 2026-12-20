package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/davidmolnarnet/firproject/internal/content"
	"github.com/davidmolnarnet/firproject/internal/preview"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "init" {
		if len(args) != 4 {
			fmt.Fprintln(stderr, "usage: firproject init <new-directory> <project-id> <title>")
			return 2
		}
		if err := content.InitProject(args[1], args[2], args[3]); err != nil {
			fmt.Fprintf(stderr, "project creation failed: %v\n", err)
			return 1
		}
		if _, err := fmt.Fprintln(stdout, "Project created."); err != nil {
			fmt.Fprintf(stderr, "output failed: %v\n", err)
			return 1
		}
		return 0
	}
	if len(args) != 2 || (args[0] != "validate" && args[0] != "show" && args[0] != "serve") {
		fmt.Fprintln(stderr, "usage: firproject <validate|show|serve> <project-directory> | firproject init <new-directory> <project-id> <title>")
		return 2
	}
	if args[0] == "serve" {
		return serve(args[1], stdout, stderr)
	}
	document, err := content.LoadProject(args[1])
	if err != nil {
		fmt.Fprintf(stderr, "validation failed: %v\n", err)
		return 1
	}
	if args[0] == "show" {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(document); err != nil {
			fmt.Fprintf(stderr, "output failed: %v\n", err)
			return 1
		}
	} else if _, err := fmt.Fprintln(stdout, "Project is valid."); err != nil {
		fmt.Fprintf(stderr, "output failed: %v\n", err)
		return 1
	}
	return 0
}

func serve(root string, stdout, stderr io.Writer) int {
	root, err := filepath.Abs(root)
	if err != nil {
		fmt.Fprintf(stderr, "resolve project directory: %v\n", err)
		return 1
	}
	code, err := preview.AccessCode()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintf(stderr, "start preview listener: %v\n", err)
		return 1
	}
	defer listener.Close()
	host := listener.Addr().String()
	handler, err := preview.New(root, host, code, log.New(stderr, "preview: ", log.LstdFlags))
	if err != nil {
		fmt.Fprintf(stderr, "start preview: %v\n", err)
		return 1
	}
	if _, err := fmt.Fprintf(stdout, "Local preview: http://%s/\nTemporary access code: %s\nKeep this code private. Press Ctrl+C to stop.\n", host, code); err != nil {
		fmt.Fprintf(stderr, "write preview information: %v\n", err)
		return 1
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    16 << 10,
	}
	if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
		fmt.Fprintf(stderr, "preview server: %v\n", err)
		return 1
	}
	return 0
}
