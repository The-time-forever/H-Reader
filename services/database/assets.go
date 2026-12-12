package database

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type assetSet struct {
	dir    string
	tx     *sql.Tx
	hashes map[string]bool
}

func (a assetSet) store(data []byte) (string, error) {
	hash := fmt.Sprintf("%x", sha256.Sum256(data))
	if a.hashes[hash] {
		return hash, nil
	}
	dir := filepath.Join(a.dir, "assets", hash[:2])
	path := filepath.Join(dir, hash)
	existing, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		if err = os.MkdirAll(dir, 0700); err != nil {
			return "", err
		}
		file, err := os.CreateTemp(dir, ".asset-*")
		if err != nil {
			return "", err
		}
		defer os.Remove(file.Name())
		_, err = file.Write(data)
		if err == nil {
			err = file.Sync()
		}
		closeErr := file.Close()
		if err != nil {
			return "", err
		}
		if closeErr != nil {
			return "", closeErr
		}
		if err = os.Link(file.Name(), path); err != nil && !os.IsExist(err) {
			return "", err
		}
		existing, err = os.ReadFile(path)
		if err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	}
	if !bytes.Equal(data, existing) {
		return "", fmt.Errorf("附件校验失败: %s", path)
	}
	if _, err = a.tx.Exec("INSERT INTO assets VALUES(?,?) ON CONFLICT(hash) DO NOTHING", hash, len(data)); err != nil {
		return "", err
	}
	a.hashes[hash] = true
	return hash, nil
}

// Replace only image fields, never user text, links or arbitrary local paths.
// References are typed objects so ordinary string content always round-trips.
func (a assetSet) transform(raw []byte, restore bool) ([]byte, error) {
	marker := []byte("data:image/")
	if restore {
		marker = []byte("hreader_asset")
	}
	if !bytes.Contains(raw, marker) {
		return raw, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	var visit func(any, string) (any, error)
	visit = func(v any, field string) (any, error) {
		image := field == "attachments" || field == "url" || field == "image"
		switch x := v.(type) {
		case string:
			if !restore && image && strings.HasPrefix(x, "data:image/") {
				prefix, encoded, ok := strings.Cut(x, ",")
				if !ok || !strings.HasSuffix(prefix, ";base64") {
					return x, nil
				}
				b, err := base64.StdEncoding.DecodeString(encoded)
				if err != nil {
					return x, nil
				}
				hash, err := a.store(b)
				if err != nil {
					return nil, err
				}
				return map[string]string{"hreader_asset": hash, "prefix": prefix}, nil
			}
		case []any:
			for i, item := range x {
				next, err := visit(item, field)
				if err != nil {
					return nil, err
				}
				x[i] = next
			}
		case map[string]any:
			if hash, ok := x["hreader_asset"].(string); restore && ok && image {
				prefix, _ := x["prefix"].(string)
				if _, err := hex.DecodeString(hash); err != nil || len(hash) != 64 || !strings.HasPrefix(prefix, "data:image/") {
					return nil, fmt.Errorf("无效附件引用")
				}
				data, err := os.ReadFile(filepath.Join(a.dir, "assets", hash[:2], hash))
				if err != nil {
					return nil, err
				}
				if fmt.Sprintf("%x", sha256.Sum256(data)) != hash {
					return nil, fmt.Errorf("附件损坏: %s", hash)
				}
				return prefix + "," + base64.StdEncoding.EncodeToString(data), nil
			}
			for k, item := range x {
				next, err := visit(item, k)
				if err != nil {
					return nil, err
				}
				x[k] = next
			}
		}
		return v, nil
	}
	out, err := visit(doc, "")
	if err != nil {
		return nil, err
	}
	return json.Marshal(out)
}
