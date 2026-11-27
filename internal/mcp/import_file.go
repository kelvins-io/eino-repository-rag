package mcp

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
)

func fileHeaderFromPath(path string) (*multipart.FileHeader, []byte, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, nil, fmt.Errorf("file_path 不能为空")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("读取文件失败: %w", err)
	}
	fh, err := fileHeaderFromBytes(filepath.Base(path), data)
	if err != nil {
		return nil, nil, err
	}
	return fh, data, nil
}

func fileHeaderFromBytes(filename string, data []byte) (*multipart.FileHeader, error) {
	filename = strings.TrimSpace(filename)
	if filename == "" {
		return nil, fmt.Errorf("filename 不能为空")
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, "file", escapeQuotes(filename)))
	h.Set("Content-Type", "application/octet-stream")
	part, err := w.CreatePart(h)
	if err != nil {
		return nil, err
	}
	if _, err := part.Write(data); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	r := multipart.NewReader(&buf, w.Boundary())
	form, err := r.ReadForm(int64(len(data)) + 1024)
	if err != nil {
		return nil, err
	}
	files := form.File["file"]
	if len(files) == 0 {
		return nil, fmt.Errorf("构造上传文件失败")
	}
	return files[0], nil
}

func escapeQuotes(s string) string {
	return strings.ReplaceAll(s, `"`, `\"`)
}
