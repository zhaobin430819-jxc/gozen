package httpclient

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
)

func (c *Client) Query(ctx context.Context, path string, headers http.Header, params url.Values, out any) error {
	return c.decode(ctx, Request{Path: path, Header: headers, Query: params}, out)
}
func (c *Client) Form(ctx context.Context, path string, headers http.Header, fields url.Values, out any) error {
	return c.decode(ctx, Request{Method: http.MethodPost, Path: path, Header: headers, ContentType: "application/x-www-form-urlencoded", Body: strings.NewReader(fields.Encode())}, out)
}

type File struct {
	Field, Name string
	Reader      io.Reader
}

// Multipart 只在内存中构造各段的头部，文件内容按需读取。
func (c *Client) Multipart(ctx context.Context, path string, headers http.Header, fields url.Values, files []File, out any) error {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, values := range fields {
		for _, v := range values {
			if err := w.WriteField(k, v); err != nil {
				return err
			}
		}
	}
	var parts []io.Reader
	for _, file := range files {
		if file.Reader == nil {
			return errors.New("missing multipart reader")
		}
		if _, err := w.CreateFormFile(file.Field, file.Name); err != nil {
			return err
		}
		parts = append(parts, bytes.NewReader(bytes.Clone(buf.Bytes())), file.Reader)
		buf.Reset()
	}
	if err := w.Close(); err != nil {
		return err
	}
	parts = append(parts, &buf)
	return c.decode(ctx, Request{Method: http.MethodPost, Path: path, Header: headers, ContentType: w.FormDataContentType(), Body: io.MultiReader(parts...)}, out)
}

func (c *Client) Download(ctx context.Context, path string, headers http.Header, dst io.Writer) error {
	return c.Stream(ctx, Request{Path: path, Header: headers}, func(src io.Reader) error { _, err := io.Copy(dst, src); return err })
}
