package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/QuackEditor/Quack/internal/httpbridge"
)

type fetchFunc func(context.Context, httpbridge.Request) ([]byte, httpbridge.Response, error)

func fetchBytes(ctx context.Context, q httpbridge.Request) ([]byte, httpbridge.Response, error) {
	var data []byte
	res, err := streamDownload(ctx, q, func(r io.Reader) error {
		var err error
		data, err = io.ReadAll(r)
		return err
	})
	if err != nil {
		return nil, res, err
	}
	return data, res, nil
}

// Run only from a worker. Use the bundled helper, even when extensions are
// disabled. In particular never send Git credentials to a PATH substitute.
func streamDownload(ctx context.Context, q httpbridge.Request, read func(io.Reader) error) (httpbridge.Response, error) {
	path, err := siblingHelper("quack-ext")
	if err != nil {
		return httpbridge.Response{}, errors.New("Install quack-ext beside quack to enable downloads")
	}
	return runDownload(ctx, path, q, read)
}

func runDownload(ctx context.Context, path string, q httpbridge.Request, read func(io.Reader) error) (httpbridge.Response, error) {
	var res httpbridge.Response
	data, err := json.Marshal(q)
	if err != nil {
		return res, err
	}
	ctx, cancel := context.WithTimeout(ctx, q.Timeout())
	defer cancel()
	cmd := backgroundCommand(ctx, path, "download")
	cmd.Dir = filepath.Dir(path)
	cmd.Stdin = bytes.NewReader(data)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return res, err
	}
	if err = cmd.Start(); err != nil {
		return res, err
	}
	res, err = readDownload(out, q.Limit, read)
	if err != nil && ctx.Err() == nil {
		// A failed consumer must not leave the helper waiting on the network.
		cancel()
		_ = cmd.Wait()
		return res, err
	}
	wait := cmd.Wait()
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	return res, wait // A failed helper may have written a partial body.
}

func readDownload(src io.Reader, limit int64, read func(io.Reader) error) (httpbridge.Response, error) {
	var res httpbridge.Response
	r := bufio.NewReader(src)
	line, err := r.ReadSlice('\n')
	if err != nil || json.Unmarshal(line, &res) != nil {
		return res, errors.New("download failed")
	}
	if res.Status != 200 {
		return res, fmt.Errorf("HTTP %d", res.Status)
	}
	body := &io.LimitedReader{R: r, N: limit + 1}
	err = read(body)
	if body.N == 0 {
		return res, errors.New("download too large")
	}
	return res, err
}
