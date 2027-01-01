package at

import (
	"bufio"
	"bytes"
	"context"
	"encoding"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

var (
	_ encoding.TextMarshaler     = responseOK
	_ encoding.TextUnmarshaler   = (*responseLineKind)(nil)
	_ encoding.BinaryMarshaler   = CSIMCommand(nil)
	_ encoding.BinaryUnmarshaler = (*CSIMCommand)(nil)
	_ encoding.TextMarshaler     = CSIMCommand(nil)
	_ encoding.TextUnmarshaler   = (*CSIMCommand)(nil)
	_ encoding.BinaryMarshaler   = CSIMResponse(nil)
	_ encoding.BinaryUnmarshaler = (*CSIMResponse)(nil)
	_ encoding.TextMarshaler     = CSIMResponse(nil)
	_ encoding.TextUnmarshaler   = (*CSIMResponse)(nil)
	_ encoding.TextMarshaler     = csimData(nil)
	_ encoding.TextUnmarshaler   = (*csimData)(nil)
	_ fmt.Stringer               = CSIMCommand(nil)
	_ fmt.Stringer               = CSIMResponse(nil)
	_ fmt.Stringer               = csimData(nil)
)

func TestResponseLineKindText(t *testing.T) {
	for _, tt := range []struct {
		label string
		kind  responseLineKind
	}{
		{"OK", responseOK},
		{"ERROR", responseError},
		{"+CSIM", responseCSIM},
		{"+CME ERROR", responseCMEError},
		{"+CMS ERROR", responseCMSError},
	} {
		t.Run(tt.label, func(t *testing.T) {
			encoded, err := tt.kind.MarshalText()
			if err != nil || string(encoded) != tt.label {
				t.Fatalf("MarshalText() = %q, %v, want %q", encoded, err, tt.label)
			}
			for _, input := range [][]byte{encoded, bytes.ToLower(encoded)} {
				var decoded responseLineKind
				if err := decoded.UnmarshalText(input); err != nil || decoded != tt.kind {
					t.Fatalf("UnmarshalText(%q) = %d, %v, want %d", input, decoded, err, tt.kind)
				}
			}
		})
	}
	t.Run("unknown labels", func(t *testing.T) {
		for _, label := range []string{"", "+CIND", "OK:", "+CSIM: 4,9000"} {
			kind := responseOK
			if err := kind.UnmarshalText([]byte(label)); err == nil || kind != responseOK {
				t.Errorf("UnmarshalText(%q) = %d, %v, want unchanged kind and an error", label, kind, err)
			}
		}
		for _, kind := range []responseLineKind{responseOther, 255} {
			if text, err := kind.MarshalText(); err == nil {
				t.Errorf("MarshalText(%d) = %q, want an error", kind, text)
			}
		}
	})
}

type scriptPort struct {
	readData string
	written  []byte
	closed   bool
}

func (p *scriptPort) Read(buf []byte) (int, error) {
	if len(p.readData) == 0 {
		return 0, io.EOF
	}
	n := copy(buf, p.readData)
	p.readData = p.readData[n:]
	return n, nil
}

func (p *scriptPort) Write(data []byte) (int, error) {
	p.written = append(p.written, data...)
	return len(data), nil
}

func (p *scriptPort) Close() error {
	p.closed = true
	return nil
}

type partialWritePort struct {
	readData string
	written  bytes.Buffer
	max      int
}

func (p *partialWritePort) Read(buf []byte) (int, error) {
	if len(p.readData) == 0 {
		return 0, io.EOF
	}
	n := copy(buf, p.readData)
	p.readData = p.readData[n:]
	return n, nil
}

func (p *partialWritePort) Write(data []byte) (int, error) {
	if len(data) > p.max {
		data = data[:p.max]
	}
	return p.written.Write(data)
}

func (p *partialWritePort) Close() error {
	return nil
}

type deadlinePort struct {
	scriptPort
	readDeadlines  []time.Time
	writeDeadlines []time.Time
}

func (p *deadlinePort) SetReadDeadline(t time.Time) error {
	p.readDeadlines = append(p.readDeadlines, t)
	return nil
}

func (p *deadlinePort) SetWriteDeadline(t time.Time) error {
	p.writeDeadlines = append(p.writeDeadlines, t)
	return nil
}

type cancelReadPort struct {
	cancel context.CancelFunc
}

func (p *cancelReadPort) Read([]byte) (int, error) {
	p.cancel()
	return 0, errIOTimedOut
}

func (p *cancelReadPort) Write(data []byte) (int, error) {
	return len(data), nil
}

func (p *cancelReadPort) Close() error {
	return nil
}

type cancelWritePort struct {
	cancel context.CancelFunc
}

func (p *cancelWritePort) Read([]byte) (int, error) {
	return 0, io.EOF
}

func (p *cancelWritePort) Write([]byte) (int, error) {
	p.cancel()
	return 0, errIOTimedOut
}

func (p *cancelWritePort) Close() error {
	return nil
}

func TestCSIMResponseUnmarshalText(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    []byte
		wantErr bool
	}{
		{name: "prefixed", input: "+CMTI: \"SM\",1\n+CSIM: 4,\"9000\"", want: []byte{0x90, 0x00}},
		{name: "multiline body", input: "noise\n+CSIM: 12,\"DEADBEEF9000\"", want: []byte{0xDE, 0xAD, 0xBE, 0xEF, 0x90, 0x00}},
		{name: "bare hex", input: "+CMTI: \"SM\",1\n9000", want: []byte{0x90, 0x00}},
		{name: "valid bare line after noise", input: "noise\n9000", want: []byte{0x90, 0x00}},
		{name: "bare quoted hex", input: `"9000"`, want: []byte{0x90, 0x00}},
		{name: "bare length and quoted hex", input: `4,"9000"`, want: []byte{0x90, 0x00}},
		{name: "bare length and hex", input: `4,9000`, want: []byte{0x90, 0x00}},
		{name: "prefixed unquoted hex", input: `+CSIM: 4,9000`, want: []byte{0x90, 0x00}},
		{name: "bad length", input: `+CSIM: 6,"9000"`, wantErr: true},
		{name: "bad hex", input: `+CSIM: 4,"90GG"`, wantErr: true},
		{name: "missing comma", input: `+CSIM: 4 "9000"`, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var response CSIMResponse
			err := response.UnmarshalText([]byte(tt.input))
			if (err != nil) != tt.wantErr {
				t.Fatalf("UnmarshalText() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}

			got, err := response.MarshalBinary()
			if err != nil {
				t.Fatalf("MarshalBinary() error = %v", err)
			}
			if !bytes.Equal(got, tt.want) {
				t.Fatalf("MarshalBinary() = % X, want % X", got, tt.want)
			}
		})
	}
}

func TestCSIMResponseMarshalText(t *testing.T) {
	response := CSIMResponse{0x90, 0x00}
	got, err := response.MarshalText()
	if err != nil {
		t.Fatalf("MarshalText() error = %v", err)
	}
	if string(got) != `4,"9000"` {
		t.Fatalf("MarshalText() = %q, want %q", string(got), `4,"9000"`)
	}
}

func TestCSIMResponseMarshalBinaryRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		data []byte
	}{
		{name: "status only", data: []byte{0x90, 0x00}},
		{name: "payload", data: []byte{0xDE, 0xAD, 0xBE, 0xEF, 0x90, 0x00}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var response CSIMResponse
			if err := response.UnmarshalBinary(tt.data); err != nil {
				t.Fatalf("UnmarshalBinary() error = %v", err)
			}

			got, err := response.MarshalBinary()
			if err != nil {
				t.Fatalf("MarshalBinary() error = %v", err)
			}
			if string(got) != string(tt.data) {
				t.Fatalf("MarshalBinary() = % X, want % X", got, tt.data)
			}
		})
	}
}

func TestCSIMResponseUnmarshalTextReportsBareDecodeError(t *testing.T) {
	var response CSIMResponse
	input := "+CMTI: 1\n" + strings.Repeat("AB", 1024) + "GG\nZZ"
	err := response.UnmarshalText([]byte(input))
	if !errors.Is(err, hex.InvalidByteError('G')) || !errors.Is(err, hex.InvalidByteError('Z')) {
		t.Fatalf("UnmarshalText() error = %v, want both invalid bytes", err)
	}
	want := "CSIM response line 2: invalid CSIM data: " + hex.InvalidByteError('G').Error() + " (and 1 more)"
	if err.Error() != want {
		t.Errorf("UnmarshalText() error = %q, want %q", err, want)
	}
}

func TestCSIMResponseUnmarshalTextRejectsBareShortResponse(t *testing.T) {
	var response CSIMResponse
	err := response.UnmarshalText([]byte("90"))
	if err == nil {
		t.Fatal("UnmarshalText() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "missing response status word") {
		t.Fatalf("UnmarshalText() error = %q, want status word error", err.Error())
	}
}

func TestCSIMResponseUnmarshalTextRejectsUnknownBareStatusWord(t *testing.T) {
	var response CSIMResponse
	err := response.UnmarshalText([]byte("DEADBEEF"))
	if err == nil {
		t.Fatal("UnmarshalText() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "unrecognized APDU status word") {
		t.Fatalf("UnmarshalText() error = %q, want status word error", err.Error())
	}
}

func TestCSIMCommandMarshalText(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want string
	}{
		{name: "APDU", data: []byte{0x00, 0xC0, 0x00, 0x00, 0x10}, want: `AT+CSIM=10,"00C0000010"`},
		{name: "empty", data: []byte{}, want: `AT+CSIM=0,""`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := bytes.Clone(tt.data)
			var command CSIMCommand
			if err := command.UnmarshalBinary(data); err != nil {
				t.Fatalf("UnmarshalBinary() error = %v", err)
			}
			if len(data) != 0 {
				data[0] ^= 0xFF
			}
			got, err := command.MarshalText()
			if err != nil {
				t.Fatalf("MarshalText() error = %v", err)
			}
			if string(got) != tt.want {
				t.Fatalf("MarshalText() = %q, want %q", got, tt.want)
			}

			var decoded CSIMCommand
			if err := decoded.UnmarshalText(got); err != nil {
				t.Fatalf("UnmarshalText() error = %v", err)
			}
			if !bytes.Equal(decoded, tt.data) {
				t.Fatalf("UnmarshalText() = % X, want % X", decoded, tt.data)
			}
			if decoded.String() != tt.want {
				t.Fatalf("String() = %q, want %q", decoded, tt.want)
			}
		})
	}
}

func TestCSIMCommandErrors(t *testing.T) {
	tests := []struct {
		name string
		run  func() error
	}{
		{name: "nil binary", run: func() error { return new(CSIMCommand).UnmarshalBinary(nil) }},
		{name: "missing prefix", run: func() error { return new(CSIMCommand).UnmarshalText([]byte(`CSIM=2,"00"`)) }},
		{name: "missing separator", run: func() error { return new(CSIMCommand).UnmarshalText([]byte("AT+CSIM=00")) }},
		{name: "invalid hex", run: func() error { return new(CSIMCommand).UnmarshalText([]byte(`AT+CSIM=2,"GG"`)) }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.run(); err == nil {
				t.Fatal("codec error = nil, want non-nil")
			}
		})
	}
}

func TestBaudRateOrDefault(t *testing.T) {
	tests := []struct {
		name string
		baud int
		want int
	}{
		{name: "default", want: defaultBaudRate},
		{name: "custom", baud: 230400, want: 230400},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := baudRateOrDefault(tt.baud); got != tt.want {
				t.Fatalf("baudRateOrDefault() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestRunKeepsBufferedDataAcrossCalls(t *testing.T) {
	port := &scriptPort{readData: "\r\n+CIND: 0,4,1,1,1,1,1,0\r\nOK\r\nAT+CSIM=4,\"00\"\r\n+CSIM: 4,\"9000\"\r\nOK\r\n"}
	reader := &Reader{
		port:   port,
		reader: bufio.NewReader(port),
	}

	got, err := reader.run(context.Background(), `AT+CSIM=4,"00"`)
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if got != `+CSIM: 4,"9000"` {
		t.Fatalf("run() = %q, want %q", got, `+CSIM: 4,"9000"`)
	}

	if string(port.written) != "AT+CSIM=4,\"00\"\r\n" {
		t.Fatalf("written commands = %q", string(port.written))
	}
}

func TestRunWritesCompleteCommand(t *testing.T) {
	port := &partialWritePort{readData: "AT+CSIM=2,\"00\"\r\n+CSIM: 4,\"9000\"\r\nOK\r\n", max: 3}
	reader := &Reader{
		port:   port,
		reader: bufio.NewReader(port),
	}

	if _, err := reader.run(context.Background(), `AT+CSIM=2,"00"`); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if got := port.written.String(); got != "AT+CSIM=2,\"00\"\r\n" {
		t.Fatalf("write = %q, want %q", got, "AT+CSIM=2,\"00\"\r\n")
	}
}

func TestRunSetsDeadlines(t *testing.T) {
	deadline := time.Now().Add(time.Minute)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	port := &deadlinePort{
		scriptPort: scriptPort{readData: "AT+CSIM=2,\"00\"\r\n+CSIM: 4,\"9000\"\r\nOK\r\n"},
	}
	reader := newReader(port)

	if _, err := reader.run(ctx, `AT+CSIM=2,"00"`); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if len(port.readDeadlines) == 0 {
		t.Fatal("SetReadDeadline was not called")
	}
	if !port.readDeadlines[0].Equal(deadline) {
		t.Fatalf("read deadline = %v, want %v", port.readDeadlines[0], deadline)
	}
	if len(port.writeDeadlines) == 0 {
		t.Fatal("SetWriteDeadline was not called")
	}
	if !port.writeDeadlines[0].Equal(deadline) {
		t.Fatalf("write deadline = %v, want %v", port.writeDeadlines[0], deadline)
	}
}

func TestRunReturnsContextWhenReadUnblocksAfterCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	port := &cancelReadPort{cancel: cancel}
	reader := newReader(port)

	_, err := reader.run(ctx, `AT+CSIM=2,"00"`)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("run() error = %v, want %v", err, context.Canceled)
	}
}

func TestRunReturnsContextWhenWriteUnblocksAfterCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	port := &cancelWritePort{cancel: cancel}
	reader := newReader(port)

	_, err := reader.run(ctx, `AT+CSIM=2,"00"`)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("run() error = %v, want %v", err, context.Canceled)
	}
}

func TestRunReturnsStructuredATErrors(t *testing.T) {
	for _, line := range []string{"ERROR", "+CME ERROR: 42", "+cMs ErRoR: 500"} {
		t.Run(line, func(t *testing.T) {
			reader := newReader(&scriptPort{readData: line + "\r\n"})
			_, err := reader.run(t.Context(), `AT+CSIM=2,"00"`)
			if err == nil || err.Error() != line {
				t.Fatalf("run() error = %v, want %q", err, line)
			}
		})
	}
}

func TestTransmitReadError(t *testing.T) {
	reader := newReader(&scriptPort{})
	_, err := reader.Transmit(t.Context(), bytes.Repeat([]byte{0xAB}, 250))
	if !errors.Is(err, io.EOF) {
		t.Fatalf("Transmit() error = %v, want EOF", err)
	}
	if got, want := err.Error(), "AT+CSIM: read response: EOF"; got != want {
		t.Fatalf("Transmit() error = %q, want %q", got, want)
	}
}

func TestTransmitReturnsNonOKStatusWord(t *testing.T) {
	port := &scriptPort{readData: "AT+CSIM=2,\"00\"\r\n+CSIM: 4,\"6A82\"\r\nOK\r\n"}
	reader := &Reader{
		port:   port,
		reader: bufio.NewReader(port),
	}

	got, err := reader.Transmit(context.Background(), []byte{0x00})
	if err != nil {
		t.Fatalf("Transmit() error = %v", err)
	}
	if !bytes.Equal(got, []byte{0x6A, 0x82}) {
		t.Fatalf("Transmit() = % X, want 6A 82", got)
	}
}

func TestTransmitRejectsShortStatusWord(t *testing.T) {
	port := &scriptPort{readData: "AT+CSIM=2,\"00\"\r\n+CSIM: 2,\"90\"\r\nOK\r\n"}
	reader := &Reader{
		port:   port,
		reader: bufio.NewReader(port),
	}

	_, err := reader.Transmit(context.Background(), []byte{0x00})
	if err == nil {
		t.Fatal("Transmit() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "invalid response status word") {
		t.Fatalf("Transmit() error = %q, want status word error", err.Error())
	}
}

func TestTransmitWaitsForCSIMResponse(t *testing.T) {
	tests := []struct {
		name     string
		response string
		want     []byte
	}{
		{
			name:     "unsolicited before CSIM",
			response: "AT+CSIM=2,\"00\"\r\n+CIND: 0,4,1,1,1,1,1,0\r\n+CSIM: 4,\"9000\"\r\nOK\r\n",
			want:     []byte{0x90, 0x00},
		},
		{
			name:     "stale result before CSIM",
			response: "+CIND: 0,4,1,1,1,1,1,0\r\nOK\r\nAT+CSIM=2,\"00\"\r\n+CSIM: 4,\"9000\"\r\nOK\r\n",
			want:     []byte{0x90, 0x00},
		},
		{
			name:     "mixed case result",
			response: "+cSiM: 4,\"9000\"\r\noK\r\n",
			want:     []byte{0x90, 0x00},
		},
		{
			name:     "ignore labels with incorrect delimiters",
			response: "ERROR: ignored\r\n+CME ERROR\r\n+CSIM\r\nOK\r\n+CSIM: 4,\"9000\"\r\nOK\r\n",
			want:     []byte{0x90, 0x00},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			port := &scriptPort{readData: tt.response}
			reader := &Reader{
				port:   port,
				reader: bufio.NewReader(port),
			}

			got, err := reader.Transmit(context.Background(), []byte{0x00})
			if err != nil {
				t.Fatalf("Transmit() error = %v", err)
			}
			if !bytes.Equal(got, tt.want) {
				t.Fatalf("Transmit() = % X, want % X", got, tt.want)
			}
		})
	}
}

func TestRun(t *testing.T) {
	tests := []struct {
		name      string
		response  string
		command   string
		want      string
		wantWrite string
		wantErr   bool
	}{
		{
			name:      "skip echo and blank lines",
			response:  "\r\nAT+CSIM=2,\"00\"\r\n\r\n+CSIM: 4,\"9000\"\r\nOK\r\n",
			command:   `AT+CSIM=2,"00"`,
			want:      `+CSIM: 4,"9000"`,
			wantWrite: "AT+CSIM=2,\"00\"\r\n",
		},
		{
			name:      "cme error",
			response:  "\r\nAT+CSIM=2,\"00\"\r\n+CME ERROR: operation not supported\r\n",
			command:   `AT+CSIM=2,"00"`,
			wantWrite: "AT+CSIM=2,\"00\"\r\n",
			wantErr:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			port := &scriptPort{readData: tt.response}
			reader := &Reader{
				port:   port,
				reader: bufio.NewReader(port),
			}

			got, err := reader.run(context.Background(), tt.command)
			if (err != nil) != tt.wantErr {
				t.Fatalf("run() error = %v, wantErr %v", err, tt.wantErr)
			}
			if string(port.written) != tt.wantWrite {
				t.Fatalf("run() wrote %q, want %q", string(port.written), tt.wantWrite)
			}
			if tt.wantErr {
				return
			}
			if got != tt.want {
				t.Fatalf("run() = %q, want %q", got, tt.want)
			}
		})
	}
}
