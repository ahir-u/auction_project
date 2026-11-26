package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalStorageKeysAndPersistence(t *testing.T) {
	dir := t.TempDir()
	store, err := NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	key, err := store.Save(ctx, PNG, []byte("original content"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.create(key, []byte("replacement")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("overwriting %s returned %v", key, err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	object, err := store.Open(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(object.Body)
	object.Body.Close()
	if err != nil || !bytes.Equal(body, []byte("original content")) || object.ContentType != "image/png" {
		t.Fatalf("stored object: body=%q type=%q err=%v", body, object.ContentType, err)
	}
	if err := store.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Open(ctx, key); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("deleted object returned %v", err)
	}
}

func TestLocalStorageRejectsTraversalAndSymlinks(t *testing.T) {
	dir := t.TempDir()
	store, err := NewLocal(filepath.Join(dir, "store"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ctx := context.Background()
	outside := filepath.Join(dir, "outside.png")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"../outside.png", outside, "..\\outside.png", "a/../outside.png", "", "anything.svg"} {
		if _, err := store.Open(ctx, key); !errors.Is(err, fs.ErrInvalid) {
			t.Fatalf("Open(%q) returned %v", key, err)
		}
		if err := store.Delete(ctx, key); !errors.Is(err, fs.ErrInvalid) {
			t.Fatalf("Delete(%q) returned %v", key, err)
		}
	}
	const symlinkKey = "00000000000000000000000000000000.png"
	if err := os.Symlink(outside, filepath.Join(dir, "store", symlinkKey)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Open(ctx, symlinkKey); err == nil {
		t.Fatal("opened a symlink outside the storage root")
	}
	if err := store.create(symlinkKey, []byte("overwrite")); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("saving over a symlink returned %v", err)
	}
}
