package download

import (
	"crypto/sha1"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

const pieceLength = 262144

func BuildWebseedTorrent(name, webseedURL string, size int64, data []byte) ([]byte, error) {
	if size <= 0 {
		size = int64(len(data))
	}
	if size <= 0 {
		return nil, fmt.Errorf("torrent size unknown")
	}

	pieces := make([]byte, 0, ((size+pieceLength-1)/pieceLength)*20)
	if len(data) == int(size) {
		for off := int64(0); off < size; off += pieceLength {
			end := off + pieceLength
			if end > size {
				end = size
			}
			sum := sha1.Sum(data[off:end])
			pieces = append(pieces, sum[:]...)
		}
	} else {
		pieceCount := (size + pieceLength - 1) / pieceLength
		zero := make([]byte, pieceLength)
		for i := int64(0); i < pieceCount; i++ {
			sum := sha1.Sum(zero)
			pieces = append(pieces, sum[:]...)
		}
	}

	info := map[string]any{
		"name":         name,
		"length":       size,
		"piece length": pieceLength,
		"pieces":       pieces,
	}
	root := map[string]any{
		"announce":   "udp://tracker.shelfbridge.local:6969/announce",
		"info":       info,
		"url-list":   []string{webseedURL},
		"created by": "shelfbridge",
	}
	return encodeDict(root)
}

func FetchFileData(client *http.Client, url string, maxBytes int64) ([]byte, int64, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, 0, fmt.Errorf("upstream status %d", resp.StatusCode)
	}
	if err := RejectHTMLResponse(resp.Header.Get("Content-Type"), nil); err != nil {
		return nil, 0, err
	}
	size := resp.ContentLength
	if size < 0 {
		size = 0
	}
	if maxBytes > 0 && size > maxBytes {
		return nil, size, fmt.Errorf("file exceeds max size")
	}
	limited := io.LimitReader(resp.Body, maxBytes)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, 0, err
	}
	if err := RejectHTMLResponse(resp.Header.Get("Content-Type"), data); err != nil {
		return nil, 0, err
	}
	if size == 0 {
		size = int64(len(data))
	}
	return data, size, nil
}

func encodeDict(v map[string]any) ([]byte, error) {
	var b strings.Builder
	if err := writeValue(&b, v); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

func writeValue(b *strings.Builder, v any) error {
	switch t := v.(type) {
	case string:
		b.WriteString(fmt.Sprintf("%d:%s", len(t), t))
	case []byte:
		b.WriteString(fmt.Sprintf("%d:", len(t)))
		b.Write(t)
	case int64:
		b.WriteString(fmt.Sprintf("i%de", t))
	case int:
		b.WriteString(fmt.Sprintf("i%de", t))
	case []string:
		b.WriteString(fmt.Sprintf("l"))
		for _, s := range t {
			if err := writeValue(b, s); err != nil {
				return err
			}
		}
		b.WriteString("e")
	case []any:
		b.WriteString("l")
		for _, item := range t {
			if err := writeValue(b, item); err != nil {
				return err
			}
		}
		b.WriteString("e")
	case map[string]any:
		b.WriteString("d")
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sortStrings(keys)
		for _, k := range keys {
			if err := writeValue(b, k); err != nil {
				return err
			}
			if err := writeValue(b, t[k]); err != nil {
				return err
			}
		}
		b.WriteString("e")
	default:
		return fmt.Errorf("unsupported bencode type %T", v)
	}
	return nil
}

func sortStrings(keys []string) {
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
}

func SizeFromHeader(h http.Header) int64 {
	if cl := strings.TrimSpace(h.Get("Content-Length")); cl != "" {
		n, err := strconv.ParseInt(cl, 10, 64)
		if err == nil && n >= 0 {
			return n
		}
	}
	return 0
}

func Int64ToBytes(n int64) []byte {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(n))
	return buf[:]
}
