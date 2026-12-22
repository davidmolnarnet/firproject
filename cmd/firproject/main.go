package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/davidmolnarnet/firproject/internal/backup"
	"github.com/davidmolnarnet/firproject/internal/content"
	"github.com/davidmolnarnet/firproject/internal/identity"
	"github.com/davidmolnarnet/firproject/internal/preview"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "backup-init" {
		if len(args) != 2 {
			fmt.Fprintln(stderr, "usage: firproject backup-init <new-dedicated-directory>")
			return 2
		}
		if err := backup.Init(context.Background(), args[1]); err != nil {
			fmt.Fprintf(stderr, "backup initialization failed: %v\n", err)
			return 1
		}
		if _, err := fmt.Fprintln(stdout, "Dedicated backup repository created."); err != nil {
			fmt.Fprintf(stderr, "output failed: %v\n", err)
			return 1
		}
		return 0
	}
	if len(args) > 0 && args[0] == "generate-password" {
		if len(args) != 1 {
			fmt.Fprintln(stderr, "usage: firproject generate-password")
			return 2
		}
		password, hash, err := identity.GeneratePassword()
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		if _, err := fmt.Fprintf(stdout, "Password (keep private): %s\nPassword hash: %s\n", password, hash); err != nil {
			fmt.Fprintf(stderr, "output failed: %v\n", err)
			return 1
		}
		return 0
	}
	if len(args) > 0 && args[0] == "serve" {
		options := flag.NewFlagSet("serve", flag.ContinueOnError)
		options.SetOutput(stderr)
		authFile := options.String("auth-file", "", "private identity JSON file outside the project")
		backupRepo := options.String("backup-repo", "", "dedicated Git backup repository, initialized with backup-init")
		port := options.Int("port", 0, "loopback port (0 selects an available port)")
		if err := options.Parse(args[1:]); err != nil {
			return 2
		}
		if options.NArg() != 1 || *port < 0 || *port > 65535 {
			fmt.Fprintln(stderr, "usage: firproject serve [--auth-file <file>] [--backup-repo <directory>] [--port <port>] <project-directory>")
			return 2
		}
		return serveWithOptions(options.Arg(0), *authFile, *backupRepo, *port, stdout, stderr)
	}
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
	if len(args) != 2 || (args[0] != "validate" && args[0] != "show") {
		fmt.Fprintln(stderr, "usage: firproject <validate|show|serve> <project-directory> | firproject init <new-directory> <project-id> <title> | firproject generate-password")
		return 2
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

func serveWithOptions(root, authFile, backupRepo string, port int, stdout, stderr io.Writer) int {
	root, err := filepath.Abs(root)
	if err != nil {
		fmt.Fprintf(stderr, "resolve project directory: %v\n", err)
		return 1
	}
	if authFile != "" {
		config, err := identity.Load(authFile, root)
		if err != nil {
			fmt.Fprintf(stderr, "load authentication: %v\n", err)
			return 1
		}
		if config.OIDC != nil && port == 0 {
			fmt.Fprintln(stderr, "OIDC requires --port with a fixed nonzero port registered at the provider")
			return 2
		}
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		fmt.Fprintf(stderr, "start preview listener: %v\n", err)
		return 1
	}
	defer listener.Close()
	host := listener.Addr().String()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var handler *preview.Server
	var code string
	logger := log.New(stderr, "preview: ", log.LstdFlags)
	if authFile != "" {
		handler, err = preview.NewWithAccounts(ctx, root, host, authFile, logger)
	} else {
		code, err = preview.AccessCode()
		if err == nil {
			handler, err = preview.New(root, host, code, logger)
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "start preview: %v\n", err)
		return 1
	}
	if backupRepo != "" {
		stopBackup, err := handler.EnableBackup(ctx, backupRepo)
		if err != nil {
			fmt.Fprintf(stderr, "configure Git backup: %v\n", err)
			return 1
		}
		defer stopBackup()
	}
	message := "Individual accounts enabled; no shared access code.\n"
	if authFile == "" {
		message = "Temporary access code: " + code + "\nKeep this code private.\n"
	}
	if _, err := fmt.Fprintf(stdout, "Local preview: http://%s/\n%sPress Ctrl+C to stop.\n", host, message); err != nil {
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
	shutdownDone := make(chan struct{})
	serveDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		select {
		case <-ctx.Done():
		case <-serveDone:
		}
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			logger.Printf("graceful shutdown: %v", err)
			if err := server.Close(); err != nil {
				logger.Printf("close preview: %v", err)
			}
		}
	}()
	serveErr := server.Serve(listener)
	close(serveDone)
	<-shutdownDone
	if serveErr != nil && serveErr != http.ErrServerClosed {
		fmt.Fprintf(stderr, "preview server: %v\n", serveErr)
		return 1
	}
	return 0
}
