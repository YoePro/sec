package linking

import (
	"fmt"
	"os"
	"strings"
)

// ResponseFileStyle is a concrete selected-toolchain serialization contract,
// never a source option or an inference from the compiler host. Zero uses
// direct argv. Additional tokenizer dialects require their own implementation.
// Rules: rules/compiler/linking.md — §§52-53,58.
type ResponseFileStyle string

const GNUResponseFile ResponseFileStyle = "gnu"

// prepareDriverArguments changes transport only: argument bytes/order and the
// driver's already-staged output stay unchanged. GNU tokenization is explicitly
// selected by a compatible toolchain producer. Existing @ operands stay direct
// so nested response-file expansion retains the driver's original context.
// Temporary paths are private transport artifacts, not canonical plan inputs.
// Rules: rules/compiler/linking.md — §§58-60,64.1.
func prepareDriverArguments(arguments []string, style ResponseFileStyle, directory string) ([]string, func(), error) {
	noop := func() {}
	if style == "" {
		return arguments, noop, nil
	}
	if style != GNUResponseFile {
		return nil, noop, fmt.Errorf("unsupported linker response-file style %q", style)
	}
	for _, argument := range arguments {
		if strings.HasPrefix(argument, "@") {
			return arguments, noop, nil
		}
	}
	encoded, err := encodeGNUResponse(arguments)
	if err != nil {
		return nil, noop, err
	}
	file, err := os.CreateTemp(directory, ".sec-link-*.rsp")
	if err != nil {
		return nil, noop, err
	}
	cleanup := func() { _ = os.Remove(file.Name()) }
	_, writeErr := file.WriteString(encoded)
	closeErr := file.Close()
	if writeErr != nil {
		cleanup()
		return nil, noop, writeErr
	}
	if closeErr != nil {
		cleanup()
		return nil, noop, closeErr
	}
	return []string{"@" + file.Name()}, cleanup, nil
}

// encodeGNUResponse serializes exact arguments using GNU/LLVM response quoting:
// every argument is double-quoted, with backslash and double-quote escaped.
// Empty strings, whitespace, apostrophes and UTF-8 bytes remain intact. NUL
// cannot be a process argument and is rejected rather than silently truncated.
// Rules: rules/compiler/linking.md — §58.
func encodeGNUResponse(arguments []string) (string, error) {
	var output strings.Builder
	for _, argument := range arguments {
		if strings.IndexByte(argument, 0) >= 0 {
			return "", fmt.Errorf("linker argument contains NUL")
		}
		output.WriteByte('"')
		for i := 0; i < len(argument); i++ {
			if argument[i] == '\\' || argument[i] == '"' {
				output.WriteByte('\\')
			}
			output.WriteByte(argument[i])
		}
		output.WriteString("\"\n")
	}
	return output.String(), nil
}
