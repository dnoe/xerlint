package main

import (
	"bufio"
	"bytes"
	"testing"
)

func FuzzMCPFraming(f *testing.F) {
	f.Add([]byte("Content-Length: 40\r\n\r\n{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"ping\"}"))
	f.Add([]byte("Content-Type: application/json\r\nContent-Length: 2\r\n\r\n{}"))
	f.Add([]byte("{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"ping\"}\n"))
	f.Add([]byte("X-Big: value\r\nX-Other: foo\r\n"))

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 64*1024 {
			return
		}
		_, _, _ = readMCPMessage(bufio.NewReader(bytes.NewReader(data)))
	})
}
