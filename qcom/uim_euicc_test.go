package qcom

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/qcom/tlv"
)

func TestUIMAddProfile(t *testing.T) {
	tr := &uimChunkTransport{fakeTransport: fakeTransport{t: t}, want: 0x68}
	c := &Client{transport: tr}
	c.logicalSlot.Store(2)
	download := uim.AddProfileRequest{ActivationCode: []byte("ab"), ConfirmationCode: new([]byte("c")), UserConsentSupported: new(uint8(1))}
	add := uimSlotCall(t, 0x68, []byte{1, 1, 0, 2, 2, 4, 0, 2, 0, 'a', 'b', 0x10, 3, 0, 1, 0, 'c', 0x11, 1, 0, 1})
	tr.calls = []transportCall{
		{check: func(req Request) {
			add.check(req)
			if tr.stream == nil {
				t.Fatal("ADD_PROFILE sent before subscription")
			}
			for _, step := range []struct {
				slot   byte
				status uint32
			}{{1, 1}, {2, 2}, {2, 5}, {2, 3}, {2, 4}} {
				fields := tlv.TLVs{tlv.Uint(1, step.slot), tlv.Uint(2, step.status)}
				if step.status == 5 {
					fields = append(fields, tlv.Bytes(0x12, []byte{5, 0, 0, 0, 0, 0, 0, 0, 1}))
				}
				if step.status == 2 {
					fields = append(fields, tlv.Uint(0x11, byte(0)))
				}
				tr.stream <- Indication{Service: uim.Service, MessageID: 0x68, TLVs: fields}
			}
		}, resp: add.resp},
		uimSlotCall(t, 0x6c, []byte{1, 1, 0, 2, 2, 1, 0, 1}),
	}
	var stages []uim.ProfileDownloadStatusEnumType
	err := c.UIMAddProfile(t.Context(), download, func(update uim.AddProfileIndication) error {
		stages = append(stages, update.ProfileDownloadStatus)
		switch update.ProfileDownloadStatus {
		case uim.ProfileDownloadInProgress:
			if update.Percentage == nil || *update.Percentage != 0 {
				t.Fatal("zero percentage missing")
			}
			if err := c.UIMAddProfile(t.Context(), download, nil); err == nil {
				t.Fatal("accepted second download")
			}
		case uim.ProfileUserConsentRequired:
			if update.ProfilePolicyRules == nil || update.ProfilePolicyRules.ProfilePolicyMask != 5 || update.ProfilePolicyRules.UserConsentNeeded != 1 {
				t.Fatalf("consent = %+v", update)
			}
			return c.UIMProfileUserConsent(t.Context(), update.Slot, true)
		}
		return nil
	})
	if err != nil || !slices.Equal(stages, []uim.ProfileDownloadStatusEnumType{
		uim.ProfileDownloadInProgress,
		uim.ProfileUserConsentRequired,
		uim.ProfileDownloadCompleteInstallationInProgress,
		uim.ProfileInstallationComplete,
	}) {
		t.Fatalf("stages = %v, err = %v", stages, err)
	}
	select {
	case <-tr.done:
	default:
		t.Fatal("subscription still active")
	}
}

func TestUIMAddProfileFailure(t *testing.T) {
	stop := errors.New("stop")
	for _, tc := range []struct {
		name         string
		cancelOnSend bool
		callbackErr  error
		wantErr      error
	}{
		{name: "modem failure"},
		{name: "cancel", cancelOnSend: true, wantErr: context.Canceled},
		{name: "callback error", callbackErr: stop, wantErr: stop},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			tr := &uimChunkTransport{fakeTransport: fakeTransport{t: t}, want: uim.MessageAddProfile}
			tr.calls = []transportCall{{check: func(Request) {
				if tc.cancelOnSend {
					cancel()
					return
				}
				tr.stream <- Indication{
					Service:   uim.Service,
					MessageID: uim.MessageAddProfile,
					TLVs: tlv.TLVs{
						tlv.Uint(1, byte(1)),
						tlv.Uint(2, uint32(uim.ProfileDownloadError)),
						tlv.Uint(0x10, uint32(uim.DownloadErrorCauseNetwork)),
					},
				}
			}, resp: successResponse(uim.MessageAddProfile)}}
			c := &Client{transport: tr}
			err := c.UIMAddProfile(ctx, uim.AddProfileRequest{ActivationCode: []byte("x")}, func(uim.AddProfileIndication) error {
				return tc.callbackErr
			})
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("error = %v, want %v", err, tc.wantErr)
				}
				return
			}
			var downloadErr *UIMDownloadError
			if !errors.As(err, &downloadErr) || downloadErr.Progress.ErrorCause == nil || *downloadErr.Progress.ErrorCause != uim.DownloadErrorCauseNetwork {
				t.Fatalf("error = %v, want modem network failure", err)
			}
		})
	}
}

func TestUIMDownloadValidation(t *testing.T) {
	for name, d := range map[string]uim.AddProfileRequest{
		"missing":             {},
		"consent flag":        {ActivationCode: []byte("x"), UserConsentSupported: new(uint8(2))},
		"invalid slot":        {Slot: 6, ActivationCode: []byte("x")},
		"activation length":   {ActivationCode: []byte(strings.Repeat("a", 257))},
		"confirmation length": {ActivationCode: []byte("x"), ConfirmationCode: new([]byte(strings.Repeat("b", 257)))},
	} {
		t.Run(name, func(t *testing.T) {
			tr := &uimChunkTransport{fakeTransport: fakeTransport{t: t}, want: uim.MessageAddProfile}
			c := &Client{transport: tr}
			if err := c.UIMAddProfile(t.Context(), d, nil); err == nil || tr.stream != nil {
				t.Fatal("invalid download accepted")
			}
		})
	}
	for name, field := range map[string]tlv.TLV{
		"policy": tlv.Bytes(0x12, make([]byte, 8)), "percentage": tlv.Uint(0x11, byte(101)), "cause": tlv.Uint(0x10, byte(1)),
	} {
		t.Run(name, func(t *testing.T) {
			var update uim.AddProfileIndication
			if err := update.UnmarshalTLVs(tlv.TLVs{tlv.Uint(1, byte(2)), tlv.Uint(2, uint32(1)), field}); err == nil && validateDownloadProgress(&update) == nil {
				t.Fatal("invalid progress accepted")
			}
		})
	}
}

func uimSlotCall(t *testing.T, id MessageID, want []byte, fields ...tlv.TLV) transportCall {
	t.Helper()
	return transportCall{check: func(req Request) {
		t.Helper()
		wire, err := req.TLVs.MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		if req.Service != uim.Service || req.MessageID != id || !bytes.Equal(wire, want) {
			t.Fatalf("UIM request %x: % X, want %x: % X", req.MessageID, wire, id, want)
		}
	}, resp: successResponse(id, fields...)}
}

func TestUIMProfileQueries(t *testing.T) {
	slot := []byte{1, 1, 0, 2}
	eid := []byte{16, 0x89, 0x01, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}
	icon := []byte{2, 0, 0x12, 0x34}
	tr := &fakeTransport{t: t, calls: []transportCall{
		uimSlotCall(t, 0x65, slot, tlv.Bytes(0x10, eid)),
		uimSlotCall(t, 0x52, slot, tlv.Bytes(0x10, []byte{2, 1, 0, 0, 0, 0, 0, 0, 0, 8, 0, 0, 0, 1, 0, 0, 0}), tlv.Bytes(0x11, []byte{8, 0, 0, 0, 1, 0, 0, 0})),
		uimSlotCall(t, 0x64, []byte{1, 1, 0, 2, 2, 4, 0, 8, 0, 0, 0},
			tlv.Bytes(0x10, []byte{2, 0x98, 0x10}), tlv.Uint(0x11, uint32(0)), tlv.Bytes(0x12, []byte{0}),
			tlv.Bytes(0x13, []byte{1, 'A'}), tlv.Bytes(0x14, []byte{2, 'B', 'C'}), tlv.Uint(0x15, uint32(2)),
			tlv.Bytes(0x16, icon), tlv.Uint(0x17, uint32(2)), tlv.Bytes(0x18, []byte{5, 0, 0, 0, 0, 0, 0, 0})),
		uimSlotCall(t, 0x6d, slot, tlv.Bytes(0x10, []byte{1, 's'}), tlv.Bytes(0x11, []byte{0})),
	}}
	c := &Client{transport: tr, clientIDs: map[ServiceType]uint8{uim.Service: 7}}
	c.logicalSlot.Store(2)
	got, err := c.UIMEID(t.Context())
	if err != nil || !bytes.Equal(got, eid[1:]) {
		t.Fatalf("UIMEID = %x, %v", got, err)
	}
	profiles, err := c.UIMProfiles(t.Context())
	if err != nil ||
		len(optionalItems(profiles.ProfileInfo)) != 2 ||
		profiles.ActiveProfileInfo == nil ||
		*profiles.ActiveProfileInfo != (*profiles.ProfileInfo)[1] ||
		profiles.ActiveProfileInfo.ProfileType != uim.ProfileTypeEmergency {
		t.Fatalf("profiles = %+v, %v", profiles, err)
	}
	info, err := CallOnce(t.Context(), c, &uim.GetProfileInfoRequest{Slot: c.LogicalSlot(), ProfileID: 8})
	iconField, _ := tr.calls[2].resp.TLVs.Find(0x16)
	clear(iconField.Value)
	if err != nil {
		t.Fatal(err)
	}
	if info.ProfileICCID == nil || info.ProfileNickname == nil || info.ProfileSPN == nil || info.ProfileName == nil || info.ProfileIconData == nil || info.ProfileIconType == nil || info.ProfileClass == nil || info.ProfilePolicyRules == nil {
		t.Fatalf("missing profile fields: %+v", info)
	}
	if !bytes.Equal(*info.ProfileICCID, []byte{0x98, 0x10}) ||
		info.ProfileState == nil ||
		*info.ProfileState != uim.ProfileStateInactive ||
		string(*info.ProfileNickname) != "" ||
		string(*info.ProfileSPN) != "A" ||
		string(*info.ProfileName) != "BC" ||
		*info.ProfileIconType != uim.ProfileIconTypePNG ||
		!bytes.Equal(*info.ProfileIconData, []byte{0x12, 0x34}) ||
		*info.ProfileClass != uim.ProfileClassOperational ||
		*info.ProfilePolicyRules != 5 {
		t.Fatalf("info = %+v, %v", info, err)
	}
	servers, err := CallOnce(t.Context(), c, &uim.EUICCDefaultServerAddressRequest{Slot: c.LogicalSlot()})
	if err != nil ||
		servers.DefaultSMDSAddress == nil ||
		servers.DefaultSMDPAddress == nil ||
		string(*servers.DefaultSMDSAddress) != "s" ||
		string(*servers.DefaultSMDPAddress) != "" {
		t.Fatalf("servers = %+v, %v", servers, err)
	}
}

func TestUIMProfileWrites(t *testing.T) {
	for _, tc := range []struct {
		name string
		id   MessageID
		wire []byte
		call func(*Client) error
	}{
		{
			"enable",
			0x53,
			[]byte{1, 1, 0, 1, 2, 4, 0, 3, 0, 0, 0, 0x10, 1, 0, 1},
			func(c *Client) error { return c.UIMSetProfileEnabled(t.Context(), 3, true) },
		},
		{"delete", 0x66, []byte{1, 1, 0, 1, 2, 4, 0, 1, 0, 0, 0}, func(c *Client) error { return c.UIMDeleteProfile(t.Context(), 1) }},
		{
			"rename",
			0x69,
			[]byte{1, 1, 0, 1, 2, 4, 0, 1, 0, 0, 0, 0x10, 2, 0, 1, 'A'},
			func(c *Client) error { return c.UIMUpdateProfileNickname(t.Context(), 1, new("A")) },
		},
		{
			"remove nickname",
			0x69,
			[]byte{1, 1, 0, 1, 2, 4, 0, 1, 0, 0, 0},
			func(c *Client) error { return c.UIMUpdateProfileNickname(t.Context(), 1, nil) },
		},
		{"remove address", 0x6d, []byte{1, 1, 0, 1, 0x10, 1, 0, 0}, func(c *Client) error {
			_, err := CallOnce(t.Context(), c, &uim.EUICCDefaultServerAddressRequest{Slot: c.LogicalSlot(), DefaultSMDPAddress: &[]byte{}})
			return err
		}},
		{"reset selected", 0x67, []byte{1, 1, 0, 1, 0x10, 8, 0, 5, 0, 0, 0, 0, 0, 0, 0}, func(c *Client) error {
			return c.UIMResetEUICCMemory(t.Context(), uim.ResetToDefaultSMDPAddress|uim.ResetTestProfiles)
		}},
		{
			"explicit full reset",
			0x67,
			[]byte{1, 1, 0, 1},
			func(c *Client) error { return c.UIMResetEUICCMemory(t.Context(), UIMResetEntireEUICC) },
		},
		{
			"switch lock",
			0x71,
			[]byte{1, 4, 0, 1, 0, 0, 0, 2, 1, 0, 1},
			func(c *Client) error {
				_, err := CallOnce(t.Context(), c, &uim.SIMProfileSwitchLockRequest{Slot: c.LogicalSlot(), Lock: uim.SIMProfileSwitchLockEnable})
				return err
			},
		},
		{
			"mapping",
			0x62,
			[]byte{1, 9, 0, 2, 2, 0, 0, 0, 1, 0, 0, 0},
			func(c *Client) error { return c.SwitchSlotExtended(t.Context(), []uim.PhysicalSlot{2, 1}) },
		},
		{
			"provisioning",
			0x6e,
			[]byte{0x10, 1, 0, 2, 0x14, 1, 0, 1},
			func(c *Client) error { return c.MapProvisioningSessionsToSlots(t.Context(), [5]uint8{2, 0, 0, 0, 1}) },
		},
		{
			"apdu behavior",
			0x6b,
			[]byte{1, 1, 0, 1, 2, 1, 0, 3, 0x10, 4, 0, 2, 0, 0, 0},
			func(c *Client) error {
				_, err := CallOnce(t.Context(), c, &uim.SetAPDUBehaviorRequest{
					Slot: c.LogicalSlot(), ChannelID: 3,
					APDUBehavior: new(uim.APDUBehaviorAutomaticGetResponseForWarning),
				})
				return err
			},
		},
		{"terminal capability", 0x6a, []byte{1, 1, 0, 1, 0x10, 8, 0, 2, 0x82, 1, 3, 0, 0x83, 0, 1}, func(c *Client) error {
			_, err := CallOnce(t.Context(), c, &uim.TerminalCapabilityRequest{
				Slot: c.LogicalSlot(),
				TerminalCapabilityTLV: &[]uim.TerminalCapabilityTLVType{
					{Tag: 0x82, Value: []byte{3}}, {Tag: 0x83, RemoveTLV: 1},
				},
			})
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := &fakeTransport{t: t, calls: []transportCall{uimSlotCall(t, tc.id, tc.wire)}}
			c := &Client{transport: tr, clientIDs: map[ServiceType]uint8{uim.Service: 7}}
			if err := tc.call(c); err != nil || tr.callCount() != 1 {
				t.Fatalf("calls = %d, err %v", tr.callCount(), err)
			}
		})
	}
}

func TestUIMProfileValidation(t *testing.T) {
	c := &Client{transport: &fakeTransport{t: t}}
	for name, fn := range map[string]func() error{
		"id zero":         func() error { return c.UIMDeleteProfile(t.Context(), 0) },
		"large id":        func() error { return c.UIMSetProfileEnabled(t.Context(), 9, false) },
		"nickname length": func() error { return c.UIMUpdateProfileNickname(t.Context(), 3, new(strings.Repeat("a", 65))) },
		"no reset flags":  func() error { return c.UIMResetEUICCMemory(t.Context(), 0) },
		"mixed reset":     func() error { return c.UIMResetEUICCMemory(t.Context(), UIMResetEntireEUICC|1) },
		"invalid slot":    func() error { return c.SwitchSlotExtended(t.Context(), []uim.PhysicalSlot{6}) },
		"profile list": func() error {
			tr := &fakeTransport{t: t, calls: []transportCall{{resp: successResponse(uim.MessageGetSIMProfile, tlv.Bytes(0x10, []byte{9}))}}}
			_, err := (&Client{transport: tr, clientIDs: map[ServiceType]uint8{uim.Service: 1}}).UIMProfiles(t.Context())
			return err
		},
		"active profile": func() error {
			tr := &fakeTransport{t: t, calls: []transportCall{{resp: successResponse(uim.MessageGetSIMProfile, tlv.Bytes(0x11, make([]byte, 8)))}}}
			_, err := (&Client{transport: tr, clientIDs: map[ServiceType]uint8{uim.Service: 1}}).UIMProfiles(t.Context())
			return err
		},
		"truncated icon": func() error {
			return new(uim.GetProfileInfoResponse).UnmarshalTLVs(withResultTLV(tlv.TLVs{tlv.Bytes(0x16, []byte{1, 0})}))
		},
		"short policy": func() error {
			return new(uim.GetProfileInfoResponse).UnmarshalTLVs(withResultTLV(tlv.TLVs{tlv.Bytes(0x18, []byte{1})}))
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := fn(); err == nil {
				t.Fatal("invalid input accepted")
			}
		})
	}
}
