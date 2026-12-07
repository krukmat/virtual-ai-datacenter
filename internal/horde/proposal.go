package horde

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/krukmat/virtual-ai-datacenter/internal/contracts"
)

var ErrInvalidProposal = errors.New("invalid Horde patch proposal")

var hunkHeader = regexp.MustCompile(`^@@ -[0-9]+(,[0-9]+)? \+[0-9]+(,[0-9]+)? @@( |$)`)

func decodePatchProposal(content string, maxPatchBytes int) (contracts.PatchProposal, error) {
	var proposal contracts.PatchProposal
	if !validJSONUnicode([]byte(content)) {
		return proposal, fmt.Errorf("%w: invalid Unicode", ErrInvalidProposal)
	}
	decoder := json.NewDecoder(strings.NewReader(content))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return proposal, fmt.Errorf("%w: expected a JSON object", ErrInvalidProposal)
	}

	var patch *string
	var files []string
	var patchSeen, filesSeen bool
	for decoder.More() {
		field, err := decoder.Token()
		if err != nil {
			return proposal, fmt.Errorf("%w: invalid object key", ErrInvalidProposal)
		}
		switch field {
		case "patch":
			if patchSeen || decoder.Decode(&patch) != nil {
				return proposal, fmt.Errorf("%w: invalid or duplicate patch field", ErrInvalidProposal)
			}
			patchSeen = true
		case "files":
			if filesSeen || decoder.Decode(&files) != nil {
				return proposal, fmt.Errorf("%w: invalid or duplicate files field", ErrInvalidProposal)
			}
			filesSeen = true
			seen := make(map[string]struct{}, len(files))
			for _, name := range files {
				if _, exists := seen[name]; exists || !validProposalPath(name) {
					return proposal, fmt.Errorf("%w: files must contain unique relative paths", ErrInvalidProposal)
				}
				seen[name] = struct{}{}
			}
		default:
			return proposal, fmt.Errorf("%w: unexpected object key", ErrInvalidProposal)
		}
	}
	token, err = decoder.Token()
	if err != nil || token != json.Delim('}') {
		return proposal, fmt.Errorf("%w: invalid object ending", ErrInvalidProposal)
	}
	if _, err := decoder.Token(); err != io.EOF {
		return proposal, fmt.Errorf("%w: trailing data", ErrInvalidProposal)
	}
	if patch == nil || len(*patch) > maxPatchBytes || !hasUnifiedHunk(*patch) {
		return proposal, fmt.Errorf("%w: expected a unified diff within the byte limit", ErrInvalidProposal)
	}
	if len(files) == 0 {
		return proposal, fmt.Errorf("%w: expected a non-empty files array", ErrInvalidProposal)
	}
	return contracts.PatchProposal{Patch: *patch, Files: files}, nil
}

func validProposalPath(name string) bool {
	return name != "." && fs.ValidPath(name) && !strings.ContainsAny(name, "\\:\x00\r\n")
}

// hasUnifiedHunk recognizes the text-diff envelope. CI checks the full diff and its effect.
func hasUnifiedHunk(patch string) bool {
	if strings.ContainsRune(patch, 0) {
		return false
	}
	var oldFile, newFile, header string
	for line := range strings.SplitSeq(patch, "\n") {
		if strings.HasPrefix(oldFile, "--- ") && len(oldFile) > 4 &&
			strings.HasPrefix(newFile, "+++ ") && len(newFile) > 4 &&
			hunkHeader.MatchString(strings.TrimSuffix(header, "\r")) &&
			len(line) > 0 && strings.ContainsRune(" +-", rune(line[0])) {
			return true
		}
		oldFile, newFile, header = newFile, header, line
	}
	return false
}

// validJSONUnicode also rejects the unpaired surrogate escapes that encoding/json
// would silently replace. JSON syntax is checked separately by the decoder.
func validJSONUnicode(data []byte) bool {
	if !utf8.Valid(data) {
		return false
	}
	for len(data) > 0 {
		index := bytes.IndexByte(data, '\\')
		if index < 0 || index+1 == len(data) {
			break
		}
		data = data[index+1:]
		if data[0] != 'u' || len(data) < 5 {
			data = data[1:]
			continue
		}
		code, _ := strconv.ParseUint(string(data[1:5]), 16, 16)
		data = data[5:]
		if code >= 0xDC00 && code <= 0xDFFF {
			return false
		}
		if code >= 0xD800 && code <= 0xDBFF {
			if len(data) < 6 || !bytes.HasPrefix(data, []byte(`\u`)) {
				return false
			}
			low, _ := strconv.ParseUint(string(data[2:6]), 16, 16)
			if low < 0xDC00 || low > 0xDFFF {
				return false
			}
			data = data[6:]
		}
	}
	return true
}
