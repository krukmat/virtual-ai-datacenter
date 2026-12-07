package horde

import (
	"errors"
	"strings"
	"testing"
)

func TestStrictPatchProposal(t *testing.T) {
	if _, err := decodePatchProposal(validContent, len(validPatch)); err != nil {
		t.Fatalf("valid proposal at byte limit: %v", err)
	}
	withUnicode := strings.Replace(validContent, "pkg/file.go", `pkg/\uD83C\uDF0D.go`, 1)
	if _, err := decodePatchProposal(withUnicode, 1024); err != nil {
		t.Fatalf("valid Unicode pair: %v", err)
	}

	for name, content := range map[string]string{
		"fenced markdown":    "```json\n" + validContent + "\n```",
		"trailing value":     validContent + " {}",
		"trailing garbage":   validContent + " !",
		"unknown key":        strings.TrimSuffix(validContent, "}") + `,"extra":false}`,
		"duplicate patch":    strings.TrimSuffix(validContent, "}") + `,"\u0070atch":"another"}`,
		"duplicate files":    strings.TrimSuffix(validContent, "}") + `,"files":["another"]}`,
		"case variant":       strings.Replace(validContent, `"files"`, `"Files"`, 1),
		"missing files":      `{"patch":"something"}`,
		"missing patch":      `{"files":["pkg/file.go"]}`,
		"null patch":         `{"patch":null,"files":["pkg/file.go"]}`,
		"wrong patch type":   `{"patch":1,"files":["pkg/file.go"]}`,
		"empty patch":        `{"patch":"","files":["pkg/file.go"]}`,
		"no diff":            `{"patch":"not a diff","files":["pkg/file.go"]}`,
		"truncated hunk":     `{"patch":"--- a/a\n+++ b/a\n@@ -1 +1 @@\n","files":["a"]}`,
		"null files":         strings.Replace(validContent, `["pkg/file.go"]`, "null", 1),
		"empty files":        strings.Replace(validContent, `["pkg/file.go"]`, "[]", 1),
		"null file":          strings.Replace(validContent, `["pkg/file.go"]`, "[null]", 1),
		"non-string file":    strings.Replace(validContent, `["pkg/file.go"]`, "[5]", 1),
		"duplicate path":     strings.Replace(validContent, `["pkg/file.go"]`, `["pkg/file.go","pkg/\u0066ile.go"]`, 1),
		"absolute path":      strings.Replace(validContent, `["pkg/file.go"]`, `["/file.go"]`, 1),
		"dot path":           strings.Replace(validContent, `["pkg/file.go"]`, `["."]`, 1),
		"parent path":        strings.Replace(validContent, `["pkg/file.go"]`, `["pkg/../file.go"]`, 1),
		"backslash path":     strings.Replace(validContent, `["pkg/file.go"]`, `["pkg\\file.go"]`, 1),
		"drive path":         strings.Replace(validContent, `["pkg/file.go"]`, `["C:/file.go"]`, 1),
		"unpaired surrogate": strings.Replace(validContent, "+new", `+\uD800`, 1),
		"invalid UTF-8":      strings.Replace(validContent, "+new", "+\xff", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := decodePatchProposal(content, 1024); !errors.Is(err, ErrInvalidProposal) {
				t.Errorf("got %v, want invalid proposal", err)
			}
		})
	}
	if _, err := decodePatchProposal(validContent, len(validPatch)-1); !errors.Is(err, ErrInvalidProposal) {
		t.Errorf("patch above byte limit: %v", err)
	}
}
