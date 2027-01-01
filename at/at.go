package at

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

const defaultBaudRate = 115200

var errIOTimedOut = errors.New("I/O timeout")

type Reader struct {
	port   io.ReadWriteCloser
	reader *bufio.Reader

	mu     sync.Mutex
	closed bool
}

type readDeadliner interface {
	SetReadDeadline(time.Time) error
}

type writeDeadliner interface {
	SetWriteDeadline(time.Time) error
}

func Open(device string, baudRate int) (*Reader, error) {
	device = strings.TrimSpace(device)
	if device == "" {
		return nil, errors.New("opening AT reader: device is empty")
	}

	port, err := openSerialPort(device, baudRateOrDefault(baudRate))
	if err != nil {
		return nil, fmt.Errorf("opening serial port %s: %w", device, err)
	}

	return newReader(port), nil
}

func newReader(port io.ReadWriteCloser) *Reader {
	return &Reader{
		port:   port,
		reader: bufio.NewReader(port),
	}
}

func baudRateOrDefault(baudRate int) int {
	if baudRate == 0 {
		return defaultBaudRate
	}
	return baudRate
}

func (d *Reader) Transmit(ctx context.Context, req []byte) ([]byte, error) {
	var command CSIMCommand
	if err := command.UnmarshalBinary(req); err != nil {
		return nil, err
	}

	textCommand, err := command.MarshalText()
	if err != nil {
		return nil, err
	}

	text, err := d.run(ctx, string(textCommand))
	if err != nil {
		return nil, fmt.Errorf("AT+CSIM: %w", err)
	}

	var response CSIMResponse
	if err := response.UnmarshalText([]byte(text)); err != nil {
		return nil, err
	}
	if len(response) < 2 {
		return nil, errors.New("AT+CSIM: invalid response status word")
	}
	return append([]byte(nil), response...), nil
}

func (d *Reader) run(ctx context.Context, command string) (string, error) {
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	default:
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return "", errors.New("using serial reader: reader is closed")
	}
	if err := d.setWriteDeadline(ctx); err != nil {
		return "", err
	}
	if err := writeFull(d.port, []byte(command+"\r\n")); err != nil {
		if err := contextIOError(ctx, err); err != nil {
			return "", err
		}
		return "", fmt.Errorf("write command: %w", err)
	}

	return d.readResponse(ctx, command)
}

type responseLineKind uint8

const (
	responseOther responseLineKind = iota
	responseOK
	responseError
	responseCSIM
	responseCMEError
	responseCMSError
)

var responseLineFormats = [...]struct {
	label    string
	hasColon bool
}{
	responseOK:       {label: "OK"},
	responseError:    {label: "ERROR"},
	responseCSIM:     {label: "+CSIM", hasColon: true},
	responseCMEError: {label: "+CME ERROR", hasColon: true},
	responseCMSError: {label: "+CMS ERROR", hasColon: true},
}

var errUnknownResponseLabel = errors.New("unknown AT response label")

// MarshalText returns the AT label, excluding any colon and parameters.
func (kind responseLineKind) MarshalText() ([]byte, error) {
	if int(kind) >= len(responseLineFormats) || responseLineFormats[kind].label == "" {
		return nil, errUnknownResponseLabel
	}
	return []byte(responseLineFormats[kind].label), nil
}

func (kind *responseLineKind) UnmarshalText(text []byte) error {
	label := string(text)
	for index, format := range responseLineFormats {
		if format.label != "" && strings.EqualFold(label, format.label) {
			*kind = responseLineKind(index)
			return nil
		}
	}
	return errUnknownResponseLabel
}

func parseResponseLine(line string) (responseLineKind, string) {
	label, body, hasColon := strings.Cut(line, ":")
	var kind responseLineKind
	if err := kind.UnmarshalText([]byte(label)); err != nil || hasColon != responseLineFormats[kind].hasColon {
		return responseOther, ""
	}
	return kind, strings.TrimSpace(body)
}

func (d *Reader) readResponse(ctx context.Context, command string) (string, error) {
	var response string
	for {
		line, err := d.readLine(ctx, command)
		if err != nil {
			return "", err
		}

		kind, _ := parseResponseLine(line)
		switch kind {
		case responseOK:
			if response != "" {
				return response, nil
			}
		case responseError, responseCMEError, responseCMSError:
			return "", errors.New(line)
		case responseCSIM:
			response = line
		}
	}
}

func (d *Reader) readLine(ctx context.Context, command string) (string, error) {
	for {
		if err := d.setReadDeadline(ctx); err != nil {
			return "", err
		}
		line, err := d.reader.ReadString('\n')
		if err != nil {
			if err := contextIOError(ctx, err); err != nil {
				return "", err
			}
			return "", fmt.Errorf("read response: %w", err)
		}

		select {
		case <-ctx.Done():
			return "", ctx.Err()
		default:
		}

		line = strings.TrimSpace(line)
		if line != "" && line != command {
			return line, nil
		}
	}
}

func contextIOError(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	deadline, ok := ctx.Deadline()
	if ok && errors.Is(err, errIOTimedOut) && !time.Now().Before(deadline) {
		return context.DeadlineExceeded
	}
	return nil
}

func (d *Reader) setWriteDeadline(ctx context.Context) error {
	port, ok := d.port.(writeDeadliner)
	if !ok {
		return nil
	}
	deadline, _ := ctx.Deadline()
	if err := port.SetWriteDeadline(deadline); err != nil {
		return fmt.Errorf("setting AT write deadline: %w", err)
	}
	return nil
}

func (d *Reader) setReadDeadline(ctx context.Context) error {
	port, ok := d.port.(readDeadliner)
	if !ok {
		return nil
	}
	deadline, _ := ctx.Deadline()
	if err := port.SetReadDeadline(deadline); err != nil {
		return fmt.Errorf("setting AT read deadline: %w", err)
	}
	return nil
}

func writeFull(w io.Writer, p []byte) error {
	for len(p) > 0 {
		n, err := w.Write(p)
		if err != nil {
			return err
		}
		if n <= 0 {
			return io.ErrShortWrite
		}
		p = p[n:]
	}
	return nil
}

func (d *Reader) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return nil
	}
	d.closed = true
	return d.port.Close()
}
