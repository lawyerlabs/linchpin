package main

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lawyerlabs/linchpin/internal/documents"
	"github.com/stretchr/testify/require"
)

func TestFileUploadValidatesMultipartBeforeSaving(t *testing.T) {
	for _, test := range []struct {
		name   string
		files  int
		size   int
		status int
	}{
		{"missing file", 0, 0, 400}, {"multiple files", 2, 1, 400}, {"oversized", 1, documents.MaxDocumentSizeBytes + 1, 413},
	} {
		t.Run(test.name, func(t *testing.T) {
			var data bytes.Buffer
			writer := multipart.NewWriter(&data)
			require.NoError(t, writer.WriteField("scope", "matter"))
			require.NoError(t, writer.WriteField("scope_id", "f28e3588-bb74-46a8-b950-90e16a4b40c6"))
			for range test.files {
				file, err := writer.CreateFormFile("file", "fixture.txt")
				require.NoError(t, err)
				_, err = file.Write(bytes.Repeat([]byte{'x'}, test.size))
				require.NoError(t, err)
			}
			require.NoError(t, writer.Close())
			req := httptest.NewRequest(http.MethodPost, "/files", &data)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			response := httptest.NewRecorder()
			(&Handlers{}).UploadWorkspaceFile(response, req)
			require.Equal(t, test.status, response.Code)
		})
	}
	req := httptest.NewRequest(http.MethodPost, "/files", strings.NewReader("invalid"))
	req.Header.Set("Content-Type", "text/plain")
	response := httptest.NewRecorder()
	(&Handlers{}).UploadWorkspaceFile(response, req)
	require.Equal(t, 400, response.Code)
}
