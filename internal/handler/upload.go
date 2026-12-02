package handler

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

var allowedImageExt = map[string]bool{
	".jpg":  true,
	".jpeg": true,
	".png":  true,
	".webp": true,
}

// SaveUploadedImage validates and stores an uploaded image in uploads/public or uploads/private.
// Returns the relative URL path (e.g. "/uploads/rooms/abc.jpg" or "/files/private/ktp/abc.jpg").
func SaveUploadedImage(r *http.Request, fieldName, subDir string, isPrivate bool, maxMB int64) (string, error) {
	file, header, err := r.FormFile(fieldName)
	if err != nil {
		if errors.Is(err, http.ErrMissingFile) {
			return "", nil
		}
		return "", err
	}
	defer file.Close()

	maxBytes := maxMB * 1024 * 1024
	if header.Size > maxBytes {
		return "", fmt.Errorf("ukuran file maksimal %d MB", maxMB)
	}

	ext := strings.ToLower(filepath.Ext(header.Filename))
	if !allowedImageExt[ext] {
		return "", fmt.Errorf("format gambar harus JPG, PNG, atau WEBP")
	}

	buf := make([]byte, 512)
	n, err := file.Read(buf)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	mimeType := http.DetectContentType(buf[:n])
	if !strings.HasPrefix(mimeType, "image/") {
		return "", fmt.Errorf("file yang diunggah bukan gambar valid")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", err
	}

	randBytes := make([]byte, 12)
	if _, err := rand.Read(randBytes); err != nil {
		return "", err
	}
	filename := hex.EncodeToString(randBytes) + ext

	scope := "public"
	urlPrefix := "/uploads"
	if isPrivate {
		scope = "private"
		urlPrefix = "/files/private"
	}

	dirPath := filepath.Join("uploads", scope, subDir)
	if err := os.MkdirAll(dirPath, 0o755); err != nil {
		return "", err
	}

	fullPath := filepath.Join(dirPath, filename)
	dst, err := os.Create(fullPath)
	if err != nil {
		return "", err
	}
	defer dst.Close()

	if _, err := io.Copy(dst, io.LimitReader(file, maxBytes+1)); err != nil {
		return "", err
	}

	return fmt.Sprintf("%s/%s/%s", urlPrefix, subDir, filename), nil
}
