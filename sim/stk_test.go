package sim

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/damonto/wwan-go/qcom"
	"github.com/damonto/wwan-go/qcom/idl/cat2"

	stkpkg "github.com/damonto/wwan-go/sim/stk"
	"github.com/damonto/wwan-go/sim/tlv"
)

func TestSTKHandle(t *testing.T) {
	raw := proactive(t,
		tlv.NewComprehension(0x01, []byte{0x01, byte(stkpkg.CommandDisplayText), 0x00}),
		tlv.NewComprehension(0x02, []byte{byte(stkpkg.DeviceUICC), byte(stkpkg.DeviceDisplay)}),
		tlv.NewComprehension(0x0D, []byte{0x04, 'H', 'i'}),
	)
	var cmd stkpkg.ProactiveCommand
	if err := cmd.UnmarshalBinary(raw); err != nil {
		t.Fatalf("UnmarshalBinary() error = %v", err)
	}
	var malformedCmd stkpkg.ProactiveCommand
	err := malformedCmd.UnmarshalBinary(proactive(t,
		tlv.NewComprehension(0x01, []byte{0x02, byte(stkpkg.CommandDisplayText), 0x00}),
		tlv.NewComprehension(0x02, []byte{byte(stkpkg.DeviceUICC), byte(stkpkg.DeviceDisplay)}),
	))
	if err != nil {
		t.Fatalf("UnmarshalBinary() malformed error = %v", err)
	}
	var unknownCmd stkpkg.ProactiveCommand
	err = unknownCmd.UnmarshalBinary(proactive(t,
		tlv.NewComprehension(0x01, []byte{0x05, 0x7f, 0x00}),
		tlv.NewComprehension(0x02, []byte{byte(stkpkg.DeviceUICC), byte(stkpkg.DeviceTerminal)}),
	))
	if err != nil {
		t.Fatalf("UnmarshalBinary() unknown error = %v", err)
	}
	var partialCmd stkpkg.ProactiveCommand
	err = partialCmd.UnmarshalBinary(proactive(t,
		tlv.NewComprehension(0x01, []byte{0x06, byte(stkpkg.CommandDisplayText), 0x00}),
		tlv.NewComprehension(0x02, []byte{byte(stkpkg.DeviceUICC), byte(stkpkg.DeviceDisplay)}),
		tlv.NewComprehension(0x0D, []byte{0x04, 'H', 'i'}),
		tlv.New(0x7e, []byte{0x01}),
	))
	if err != nil {
		t.Fatalf("UnmarshalBinary() partial error = %v", err)
	}
	var setupEventCmd stkpkg.ProactiveCommand
	err = setupEventCmd.UnmarshalBinary(proactive(t,
		tlv.NewComprehension(0x01, []byte{0x04, byte(stkpkg.CommandSetupEventList), 0x00}),
		tlv.NewComprehension(0x02, []byte{byte(stkpkg.DeviceUICC), byte(stkpkg.DeviceTerminal)}),
		tlv.NewComprehension(0x19, []byte{byte(stkpkg.EventDataAvailable), byte(stkpkg.EventChannelStatus)}),
	))
	if err != nil {
		t.Fatalf("UnmarshalBinary() setup event list error = %v", err)
	}

	tests := []struct {
		name      string
		callbacks STKCallbacks
		command   stkpkg.Command
		want      stkpkg.ResultCode
		wantErr   bool
	}{
		{
			name: "callback",
			callbacks: STKCallbacks{DisplayText: func(context.Context, stkpkg.DisplayTextCommand) (stkpkg.TerminalResponse, error) {
				return stkpkg.OK(), nil
			}},
			want: stkpkg.ResultCommandPerformed,
		},
		{
			name:    "setup event list",
			command: setupEventCmd.Command,
			want:    stkpkg.ResultCommandPerformed,
		},
		{
			name: "missing callback",
			want: stkpkg.ResultCommandBeyondTerminalCapabilities,
		},
		{
			name: "callback error sends unable",
			callbacks: STKCallbacks{DisplayText: func(context.Context, stkpkg.DisplayTextCommand) (stkpkg.TerminalResponse, error) {
				return stkpkg.TerminalResponse{}, errors.New("screen busy")
			}},
			want:    stkpkg.ResultTerminalUnableToProcess,
			wantErr: true,
		},
		{
			name: "malformed command sends required values missing",
			callbacks: STKCallbacks{DisplayText: func(context.Context, stkpkg.DisplayTextCommand) (stkpkg.TerminalResponse, error) {
				return stkpkg.OK(), nil
			}},
			command: malformedCmd.Command,
			want:    stkpkg.ResultRequiredValuesMissing,
		},
		{
			name:    "unknown command sends type not understood",
			command: unknownCmd.Command,
			want:    stkpkg.ResultCommandTypeNotUnderstood,
		},
		{
			name: "partial comprehension adjusts successful response",
			callbacks: STKCallbacks{DisplayText: func(context.Context, stkpkg.DisplayTextCommand) (stkpkg.TerminalResponse, error) {
				return stkpkg.OK(), nil
			}},
			command: partialCmd.Command,
			want:    stkpkg.ResultPartialComprehension,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeSTKTransport{}
			stk, err := newSTK(transport)
			if err != nil {
				t.Fatalf("newSTK() error = %v", err)
			}
			command := tt.command
			if command == nil {
				command = cmd.Command
			}
			err = stk.Handle(context.Background(), STKSession{Command: command}, tt.callbacks)
			if tt.wantErr {
				if err == nil {
					t.Fatal("Handle() error = nil, want non-nil")
				}
			} else if err != nil {
				t.Fatalf("Handle() error = %v", err)
			}
			if len(transport.responses) != 1 {
				t.Fatalf("responses = %d, want 1", len(transport.responses))
			}
			result := transport.responses[0][len(transport.responses[0])-1]
			if stkpkg.ResultCode(result) != tt.want {
				t.Fatalf("result = 0x%02X, want 0x%02X", result, tt.want)
			}
		})
	}
}

func TestProfileFromCallbacksAdvertisesModemOwnedBIP(t *testing.T) {
	profile := ProfileFromCallbacks(STKCallbacks{})
	commands := profile.ProactiveCommandTypes()

	tests := []struct {
		name string
		cmd  stkpkg.CommandType
	}{
		{"open channel", stkpkg.CommandOpenChannel},
		{"close channel", stkpkg.CommandCloseChannel},
		{"receive data", stkpkg.CommandReceiveData},
		{"send data", stkpkg.CommandSendData},
		{"get channel status", stkpkg.CommandGetChannelStatus},
		{"setup event list", stkpkg.CommandSetupEventList},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !slices.Contains(commands, tt.cmd) {
				t.Fatalf("ProactiveCommandTypes() = %v, want %v", commands, tt.cmd)
			}
		})
	}
}

func TestFullSTKProfileIncludesInteractiveCommands(t *testing.T) {
	commands := FullSTKProfile().ProactiveCommandTypes()

	tests := []struct {
		name string
		cmd  stkpkg.CommandType
	}{
		{"setup menu", stkpkg.CommandSetupMenu},
		{"select item", stkpkg.CommandSelectItem},
		{"display text", stkpkg.CommandDisplayText},
		{"get input", stkpkg.CommandGetInput},
		{"get inkey", stkpkg.CommandGetInkey},
		{"send ussd", stkpkg.CommandSendUSSD},
		{"setup call", stkpkg.CommandSetupCall},
		{"open channel", stkpkg.CommandOpenChannel},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !slices.Contains(commands, tt.cmd) {
				t.Fatalf("FullSTKProfile().ProactiveCommandTypes() = %v, want %v", commands, tt.cmd)
			}
		})
	}
}

func TestProvideLocalInfoDefaultResponses(t *testing.T) {
	tests := []struct {
		name      string
		qualifier byte
		want      stkpkg.ResultCode
		wantTLV   byte
		wantTag   byte
		wantValue func([]byte) bool
	}{
		{
			name:      "date time zone",
			qualifier: 0x03,
			want:      stkpkg.ResultCommandPerformed,
			wantTLV:   0x26,
			wantTag:   0xA6,
			wantValue: func(value []byte) bool {
				return len(value) == 7
			},
		},
		{
			name:      "language",
			qualifier: 0x04,
			want:      stkpkg.ResultCommandPerformed,
			wantTLV:   0x2D,
			wantTag:   0xAD,
			wantValue: func(value []byte) bool {
				return string(value) == "en"
			},
		},
		{
			name:      "unsupported",
			qualifier: 0x7F,
			want:      stkpkg.ResultCommandBeyondTerminalCapabilities,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := stkpkg.SimpleCommand{CommandFrame: stkpkg.CommandFrame{
				Details: stkpkg.CommandDetails{Number: 1, Type: stkpkg.CommandProvideLocalInfo, Qualifier: tt.qualifier},
				Devices: stkpkg.DeviceIdentities{Source: stkpkg.DeviceUICC, Destination: stkpkg.DeviceTerminal},
			}}
			resp := provideLocalInfoResponse(cmd)
			if resp.Result != tt.want {
				t.Fatalf("Result = 0x%02X, want 0x%02X", resp.Result, tt.want)
			}

			data, err := resp.MarshalFor(cmd)
			if err != nil {
				t.Fatalf("MarshalFor() error = %v", err)
			}
			var items tlv.Items
			if err := items.UnmarshalBinary(data); err != nil {
				t.Fatalf("UnmarshalBinary() error = %v", err)
			}
			if tt.wantTLV == 0 {
				if len(items) != 3 {
					t.Fatalf("terminal response TLVs = %d, want 3: % X", len(items), data)
				}
				for _, tag := range []byte{0x26, 0x2D} {
					item, ok := items.Find(tag)
					if ok {
						t.Fatalf("terminal response includes TLV 0x%02X = % X, want absent", tag, item.Value)
					}
				}
				return
			}
			item, ok := items.Find(tt.wantTLV)
			if !ok {
				t.Fatalf("terminal response = % X, want TLV 0x%02X", data, tt.wantTLV)
			}
			if len(items) != 4 {
				t.Fatalf("terminal response TLVs = %d, want 4: % X", len(items), data)
			}
			if item.Tag != tt.wantTag {
				t.Fatalf("TLV tag = 0x%02X, want 0x%02X", item.Tag, tt.wantTag)
			}
			if !tt.wantValue(item.Value) {
				t.Fatalf("TLV 0x%02X value = % X", tt.wantTLV, item.Value)
			}
		})
	}
}

func TestSTKRunCancelsTransportContextOnHandleError(t *testing.T) {
	var cmd stkpkg.ProactiveCommand
	err := cmd.UnmarshalBinary(proactive(t,
		tlv.NewComprehension(0x01, []byte{0x01, byte(stkpkg.CommandDisplayText), 0x00}),
		tlv.NewComprehension(0x02, []byte{byte(stkpkg.DeviceUICC), byte(stkpkg.DeviceDisplay)}),
		tlv.NewComprehension(0x0D, []byte{0x04, 'H', 'i'}),
	))
	if err != nil {
		t.Fatalf("UnmarshalBinary() error = %v", err)
	}

	transport := &cancelAwareSTKTransport{
		command:  STKSession{Command: cmd.Command},
		canceled: make(chan struct{}),
	}
	stk, err := newSTK(transport)
	if err != nil {
		t.Fatalf("newSTK() error = %v", err)
	}

	callbacks := STKCallbacks{
		DisplayText: func(context.Context, stkpkg.DisplayTextCommand) (stkpkg.TerminalResponse, error) {
			return stkpkg.TerminalResponse{}, errors.New("screen busy")
		},
	}

	if err := stk.Run(context.Background(), callbacks); err == nil {
		t.Fatal("Run() error = nil, want callback error")
	}
	select {
	case <-transport.canceled:
	case <-time.After(time.Second):
		t.Fatal("transport command context was not canceled")
	}
}

func TestSTKRunReturnsTransportStreamError(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{name: "MBIM watch failure", err: errors.New("modem disconnected")},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &cancelAwareSTKTransport{
				command:  STKSession{Err: tt.err},
				canceled: make(chan struct{}),
			}
			stk, err := newSTK(transport)
			if err != nil {
				t.Fatalf("newSTK() error = %v", err)
			}

			err = stk.Run(context.Background(), STKCallbacks{})
			if !errors.Is(err, tt.err) {
				t.Fatalf("Run() error = %v, want %v", err, tt.err)
			}
			select {
			case <-transport.canceled:
			case <-time.After(time.Second):
				t.Fatal("transport command context was not canceled")
			}
		})
	}
}

func TestQCOMEventConfirmation(t *testing.T) {
	yes := true
	no := false
	tests := []struct {
		name     string
		command  stkpkg.Command
		response stkpkg.TerminalResponse
		wantOK   bool
		wantUser *bool
		wantIcon *bool
	}{
		{
			name:     "open channel success confirms user",
			command:  stkpkg.OpenChannelCommand{},
			response: stkpkg.OK(),
			wantOK:   true,
			wantUser: &yes,
			wantIcon: &no,
		},
		{
			name:     "open channel failure rejects user",
			command:  stkpkg.OpenChannelCommand{},
			response: stkpkg.Result(stkpkg.ResultBearerIndependentProtocolError),
			wantOK:   true,
			wantUser: &no,
			wantIcon: &no,
		},
		{
			name:     "close channel confirms icon only",
			command:  stkpkg.CloseChannelCommand{},
			response: stkpkg.OK(),
			wantOK:   true,
			wantIcon: &no,
		},
		{
			name: "refresh confirms icon only",
			command: stkpkg.SimpleCommand{CommandFrame: stkpkg.CommandFrame{
				Details: stkpkg.CommandDetails{Type: stkpkg.CommandRefresh},
			}},
			response: stkpkg.OK(),
			wantOK:   true,
			wantIcon: &no,
		},
		{
			name: "modem handled simple commands confirm icon",
			command: stkpkg.SimpleCommand{CommandFrame: stkpkg.CommandFrame{
				Details: stkpkg.CommandDetails{Type: stkpkg.CommandSendSMS},
			}},
			response: stkpkg.OK(),
			wantOK:   true,
			wantIcon: &no,
		},
		{
			name:     "display text uses terminal response",
			command:  stkpkg.DisplayTextCommand{},
			response: stkpkg.OK(),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := qcomEventConfirmation(tt.command, tt.response)
			if ok != tt.wantOK {
				t.Fatalf("qcomEventConfirmation() ok = %v, want %v", ok, tt.wantOK)
			}
			assertOptionalBool(t, "UserConfirmed", got.UserConfirmed, tt.wantUser)
			assertOptionalBool(t, "IconDisplayed", got.IconDisplayed, tt.wantIcon)
		})
	}
}

func TestQCOMResponseKind(t *testing.T) {
	tests := []struct {
		name string
		cmd  qcom.CATCommand
		want stkResponseKind
	}{
		{name: "missing metadata", want: stkResponseDefault},
		{
			name: "terminal response",
			cmd: qcom.CATCommand{
				ExpectedResponse:      cat2.ExpectedResponseTr,
				ExpectedResponseKnown: true,
			},
			want: stkResponseTerminal,
		},
		{
			name: "event confirmation",
			cmd: qcom.CATCommand{
				ExpectedResponse:      cat2.ExpectedResponseEventConf,
				ExpectedResponseKnown: true,
			},
			want: stkResponseEventConfirmation,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := qcomResponseKind(tt.cmd); got != tt.want {
				t.Fatalf("qcomResponseKind() = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestSTKHandlesModemOwnedBIP(t *testing.T) {
	tests := []struct {
		name    string
		command stkpkg.Command
	}{
		{
			name: "open channel",
			command: stkpkg.OpenChannelCommand{
				CommandFrame: stkpkg.CommandFrame{
					Details: stkpkg.CommandDetails{Number: 1, Type: stkpkg.CommandOpenChannel},
					Devices: stkpkg.DeviceIdentities{Source: stkpkg.DeviceUICC, Destination: stkpkg.DeviceTerminal},
				},
				Immediate:          true,
				TransportLevel:     &stkpkg.TransportLevel{Protocol: stkpkg.TransportTCPClientRemote, Port: 443},
				DestinationAddress: &stkpkg.OtherAddress{Type: stkpkg.AddressTypeIPv4, Address: []byte{192, 0, 2, 1}},
			},
		},
		{name: "close channel", command: stkpkg.CloseChannelCommand{ChannelID: 1}},
		{name: "send data", command: stkpkg.SendDataCommand{ChannelID: 1, Data: []byte("x")}},
		{name: "receive data", command: stkpkg.ReceiveDataCommand{ChannelID: 1, Length: 1}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := &fakeSTKTransport{}
			toolkit, err := newSTK(transport)
			if err != nil {
				t.Fatalf("newSTK() error = %v", err)
			}

			err = toolkit.Handle(context.Background(), STKSession{
				Command:      tt.command,
				responseKind: stkResponseEventConfirmation,
			}, STKCallbacks{})
			if err != nil {
				t.Fatalf("Handle() error = %v", err)
			}
			if len(transport.responses) != 1 {
				t.Fatalf("responses = %d, want 1", len(transport.responses))
			}
			if got := transport.responses[0][len(transport.responses[0])-1]; got != byte(stkpkg.ResultCommandPerformed) {
				t.Fatalf("result = 0x%02X, want success", got)
			}
		})
	}
}

type fakeSTKTransport struct {
	responses [][]byte
}

func (t *fakeSTKTransport) Commands(context.Context, stkpkg.Profile) (<-chan STKSession, error) {
	ch := make(chan STKSession)
	close(ch)
	return ch, nil
}

func (t *fakeSTKTransport) Respond(_ context.Context, session STKSession, response stkpkg.TerminalResponse) error {
	data, err := response.MarshalFor(session.Command)
	if err != nil {
		return err
	}
	t.responses = append(t.responses, data)
	return nil
}

func (t *fakeSTKTransport) Envelope(context.Context, []byte) (stkpkg.EnvelopeResponse, error) {
	return stkpkg.EnvelopeResponse{SW1: 0x90, SW2: 0x00}, nil
}

type cancelAwareSTKTransport struct {
	command   STKSession
	canceled  chan struct{}
	responses [][]byte
}

func (t *cancelAwareSTKTransport) Commands(ctx context.Context, _ stkpkg.Profile) (<-chan STKSession, error) {
	ch := make(chan STKSession, 1)
	ch <- t.command
	go func() {
		<-ctx.Done()
		close(t.canceled)
	}()
	return ch, nil
}

func (t *cancelAwareSTKTransport) Respond(_ context.Context, session STKSession, response stkpkg.TerminalResponse) error {
	data, err := response.MarshalFor(session.Command)
	if err != nil {
		return err
	}
	t.responses = append(t.responses, data)
	return nil
}

func (t *cancelAwareSTKTransport) Envelope(context.Context, []byte) (stkpkg.EnvelopeResponse, error) {
	return stkpkg.EnvelopeResponse{SW1: 0x90, SW2: 0x00}, nil
}

func assertOptionalBool(t *testing.T, name string, got, want *bool) {
	t.Helper()
	if got == nil || want == nil {
		if got != want {
			t.Fatalf("%s = %v, want %v", name, got, want)
		}
		return
	}
	if *got != *want {
		t.Fatalf("%s = %v, want %v", name, *got, *want)
	}
}

func proactive(t *testing.T, tlvs ...tlv.Item) []byte {
	t.Helper()
	body, err := tlv.Items(tlvs).MarshalBinary()
	if err != nil {
		t.Fatalf("tlv.Items.MarshalBinary() error = %v", err)
	}
	raw, err := tlv.WrapBER(stkpkg.TagProactiveCommand, body)
	if err != nil {
		t.Fatalf("tlv.WrapBER() error = %v", err)
	}
	return raw
}
