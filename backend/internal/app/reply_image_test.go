package app

import (
	"bytes"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func mediaRequest(t *testing.T, url string, fields map[string]string, field string, images ...[]byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := form.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	for _, data := range images {
		name := "demo.png"
		if http.DetectContentType(data) == "video/mp4" {
			name = "recording.mp4"
		}
		f, err := form.CreateFormFile(field, name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest("POST", url, &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	return req
}

func demoPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestRejectInvalidReplyMaterials(t *testing.T) {
	pic := demoPNG(t)
	for _, tc := range []struct {
		field string
		files [][]byte
	}{
		{"image", [][]byte{pic}},
		{"files", [][]byte{pic[:len(pic)/2]}},
		{"files", [][]byte{[]byte("not an image")}},
		{"files", [][]byte{make([]byte, maxReplyImage+1)}},
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = mediaRequest(t, "/reply", nil, tc.field, tc.files...)
		if _, err := bindReplyImage(c, &struct{}{}); err == nil {
			t.Fatalf("invalid upload accepted: field=%s", tc.field)
		}
	}
}
