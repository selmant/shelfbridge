package download

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

type byteRange struct {
	start int64
	end   int64
}

func parseByteRange(header string, size int64) ([]byteRange, error) {
	if !strings.HasPrefix(header, "bytes=") {
		return nil, fmt.Errorf("unsupported range unit")
	}
	spec := strings.TrimSpace(strings.TrimPrefix(header, "bytes="))
	if spec == "" {
		return nil, fmt.Errorf("empty range")
	}
	if strings.Contains(spec, ",") {
		return nil, fmt.Errorf("multiple ranges not supported")
	}

	var ranges []byteRange
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		start, end, ok := strings.Cut(part, "-")
		if !ok {
			return nil, fmt.Errorf("invalid range %q", part)
		}
		var br byteRange
		switch {
		case start == "":
			suffix, err := strconv.ParseInt(end, 10, 64)
			if err != nil || suffix <= 0 {
				return nil, fmt.Errorf("invalid suffix range %q", part)
			}
			if suffix > size {
				suffix = size
			}
			br.start = size - suffix
			br.end = size - 1
		case end == "":
			var err error
			br.start, err = strconv.ParseInt(start, 10, 64)
			if err != nil || br.start < 0 {
				return nil, fmt.Errorf("invalid start range %q", part)
			}
			br.end = size - 1
		default:
			var err error
			br.start, err = strconv.ParseInt(start, 10, 64)
			if err != nil || br.start < 0 {
				return nil, fmt.Errorf("invalid start range %q", part)
			}
			br.end, err = strconv.ParseInt(end, 10, 64)
			if err != nil || br.end < br.start {
				return nil, fmt.Errorf("invalid end range %q", part)
			}
		}
		if br.start >= size {
			return nil, fmt.Errorf("range start out of bounds")
		}
		if br.end >= size {
			br.end = size - 1
		}
		ranges = append(ranges, br)
	}
	if len(ranges) == 0 {
		return nil, fmt.Errorf("empty range")
	}
	return ranges, nil
}

func writeByteRange(w http.ResponseWriter, ranges []byteRange, size int64, contentType, filename string, body io.Reader) error {
	if len(ranges) != 1 {
		return fmt.Errorf("multiple ranges not supported")
	}
	br := ranges[0]
	length := br.end - br.start + 1
	if _, err := io.CopyN(io.Discard, body, br.start); err != nil {
		return err
	}
	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", br.start, br.end, size))
	w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, sanitize(filename)))
	w.WriteHeader(http.StatusPartialContent)
	_, err := io.Copy(w, io.LimitReader(body, length))
	return err
}
