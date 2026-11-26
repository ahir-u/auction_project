package storage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
)

type Format string

const (
	JPEG Format = "jpeg"
	PNG  Format = "png"
	WebP Format = "webp"
)

type Object struct {
	Body        io.ReadCloser
	ContentType string
	Size        int64
}

type Store interface {
	Save(context.Context, Format, []byte) (string, error)
	Open(context.Context, string) (Object, error)
	Delete(context.Context, string) error
}

type Local struct {
	root *os.Root
}

func NewLocal(directory string) (*Local, error) {
	if err := os.MkdirAll(directory, 0700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	return &Local{root: root}, nil
}

func (l *Local) Close() error { return l.root.Close() }

func (l *Local) Save(ctx context.Context, format Format, data []byte) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var random [16]byte
	rand.Read(random[:])
	key := hex.EncodeToString(random[:]) + "." + string(format)
	if err := l.create(key, data); err != nil {
		return "", err
	}
	return key, nil
}

func (l *Local) create(key string, data []byte) error {
	if keyFormat(key) == "" {
		return fs.ErrInvalid
	}
	file, err := l.root.OpenFile(key, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	err = errors.Join(writeErr, file.Close())
	if err == nil {
		err = l.syncDirectory()
	}
	if err != nil {
		return errors.Join(err, l.root.Remove(key))
	}
	return nil
}

func (l *Local) syncDirectory() error {
	directory, err := l.root.Open(".")
	if err != nil {
		return err
	}
	return errors.Join(directory.Sync(), directory.Close())
}

func (l *Local) Open(ctx context.Context, key string) (Object, error) {
	if err := ctx.Err(); err != nil {
		return Object{}, err
	}
	format := keyFormat(key)
	if format == "" {
		return Object{}, fs.ErrInvalid
	}
	info, err := l.root.Lstat(key)
	if err != nil {
		return Object{}, err
	}
	if !info.Mode().IsRegular() {
		return Object{}, fs.ErrInvalid
	}
	file, err := l.root.Open(key)
	if err != nil {
		return Object{}, err
	}
	return Object{Body: file, ContentType: "image/" + string(format), Size: info.Size()}, nil
}

func (l *Local) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if keyFormat(key) == "" {
		return fs.ErrInvalid
	}
	err := l.root.Remove(key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func keyFormat(key string) Format {
	id, extension, found := strings.Cut(key, ".")
	if !found || len(id) != 32 || strings.Trim(id, "0123456789abcdef") != "" {
		return ""
	}
	switch format := Format(extension); format {
	case JPEG, PNG, WebP:
		return format
	default:
		return ""
	}
}
