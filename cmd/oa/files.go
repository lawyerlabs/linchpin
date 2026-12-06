package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"

	"github.com/google/uuid"
	"github.com/lawyerlabs/linchpin/internal/documents"
)

func (a *cliApp) runFiles(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("files subcommand required")
	}
	command := args[0]
	fs := flag.NewFlagSet("files "+command, flag.ContinueOnError)
	fs.SetOutput(a.stderr)
	var scope, scopeID, fileID, filePath string
	var confirmed bool
	switch command {
	case "list", "upload", "share", "unshare":
		fs.StringVar(&scope, "scope", "", "matter or task")
		fs.StringVar(&scopeID, "scope-id", "", "Destination ID")
	case "download":
	default:
		return fmt.Errorf("unknown files subcommand %q", command)
	}
	if command == "download" || command == "share" || command == "unshare" {
		fs.StringVar(&fileID, "file-id", "", "File ID")
	}
	if command == "upload" {
		fs.StringVar(&filePath, "file", "", "Local file path")
	}
	if command == "share" {
		fs.BoolVar(&confirmed, "confirm", false, "Allow readers of the named destination to access this file")
	}
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if command == "download" || command == "share" || command == "unshare" {
		if uuid.Validate(fileID) != nil {
			return errors.New("valid --file-id required")
		}
	}
	if command == "upload" || command == "share" || command == "unshare" || scope != "" || scopeID != "" {
		if (scope != "matter" && scope != "task") || uuid.Validate(scopeID) != nil {
			return errors.New("supply --scope matter or task and a valid --scope-id")
		}
	}
	if command == "share" && !confirmed {
		return errors.New("--confirm is required to share with the destination audience")
	}
	cfg, client, err := a.loadAuthenticatedClient()
	if err != nil {
		return err
	}
	route := path.Join("/api/v1/tenants", cfg.TenantID, "files")
	var result json.RawMessage
	switch command {
	case "list":
		q := url.Values{}
		if scope != "" {
			q.Set("scope", scope)
			q.Set("scope_id", scopeID)
		}
		err = client.request(ctx, http.MethodGet, withQuery(route, q), nil, client.apiToken, &result)
	case "share":
		body := map[string]any{"scope": scope, "scope_id": scopeID, "confirmed": true}
		err = client.request(ctx, http.MethodPost, path.Join(route, fileID, "shares"), body, client.apiToken, &result)
	case "unshare":
		return client.request(ctx, http.MethodDelete, path.Join(route, fileID, "shares", scope, scopeID), nil, client.apiToken, nil)
	case "download":
		content, err := client.requestRaw(ctx, http.MethodGet, path.Join(route, fileID, "download"), nil, client.apiToken)
		if err != nil {
			return err
		}
		_, err = a.stdout.Write(content)
		return err
	case "upload":
		file, err := os.Open(filePath)
		if err != nil {
			return err
		}
		defer func() { _ = file.Close() }()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		// The multipart writer writes to memory and has no fallible underlying writer.
		_ = form.WriteField("scope", scope)
		_ = form.WriteField("scope_id", scopeID)
		part, _ := form.CreateFormFile("file", filepath.Base(filePath))
		n, err := io.Copy(part, io.LimitReader(file, documents.MaxDocumentSizeBytes+1))
		if err != nil {
			return err
		}
		if n > documents.MaxDocumentSizeBytes || n == 0 {
			return fmt.Errorf("file size must be between 1 and %d bytes", documents.MaxDocumentSizeBytes)
		}
		_ = form.Close()
		if err = client.sendMultipart(ctx, route, form.FormDataContentType(), &body, &result); err != nil {
			return err
		}
	}
	if err != nil {
		return err
	}
	return printJSON(a.stdout, result)
}
