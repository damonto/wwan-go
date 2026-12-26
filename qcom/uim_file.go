package qcom

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"

	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/qcom/tlv"
)

type FileStructure byte

const (
	FileStructureTransparent FileStructure = 0x41
	FileStructureLinearFixed FileStructure = 0x42
	FileStructureCyclic      FileStructure = 0x46 // ETSI TS 102 221, shareable cyclic EF.
)

type FileType byte

const (
	FileTypeWorkingEF FileType = 0x21
	FileTypeDFOrADF   FileType = 0x38
)

type FileAttributes struct {
	FileStructure      FileStructure
	FileType           FileType
	FileID             uint16
	RecordSize         uint16
	RecordCount        uint16
	FileSize           uint16
	ReadSecurity       UIMFileSecurity
	WriteSecurity      UIMFileSecurity
	IncreaseSecurity   UIMFileSecurity
	DeactivateSecurity UIMFileSecurity
	ActivateSecurity   UIMFileSecurity
	Raw                []byte
}

type File struct {
	Session uim.SessionType
	AID     []byte
	Path    []byte
}

// CardSessionForSlot returns the card-level UIM session for a one-based slot.
func CardSessionForSlot(slot uint8) (uim.SessionType, error) {
	switch slot {
	case 1:
		return uim.SessionTypeCardOnSlot1, nil
	case 2:
		return uim.SessionTypeCardOnSlot2, nil
	case 3:
		return uim.SessionTypeCardOnSlot3, nil
	case 4:
		return uim.SessionTypeCardOnSlot4, nil
	case 5:
		return uim.SessionTypeCardOnSlot5, nil
	default:
		return 0, fmt.Errorf("mapping card session: slot %d is out of range", slot)
	}
}

type TransparentRead struct {
	File        File
	Offset      uint16
	Length      uint16
	EncryptData bool
}

type TransparentWrite struct {
	File   File
	Offset uint16
	Data   []byte
}

type RecordRead struct {
	File       File
	Record     uint16
	Length     uint16
	LastRecord uint16
}

type RecordWrite struct {
	File   File
	Record uint16
	Data   []byte
}

// UIMSecurityAttributeLogic describes how a file's access conditions combine.
type UIMSecurityAttributeLogic uint8

// UIMSecurityAttribute is a mask of credentials required for file access.
type UIMSecurityAttribute uint16

// UIMFileSecurity contains one file-operation access rule.
type UIMFileSecurity struct {
	Logic      UIMSecurityAttributeLogic
	Attributes UIMSecurityAttribute
}

// UIMTransparentReadResult contains transparent file bytes and encryption state.
type UIMTransparentReadResult struct {
	Data           []byte
	Encrypted      bool
	EncryptedKnown bool
}

// FileAttributes reads file metadata and the card's original response.
func (c *Client) FileAttributes(ctx context.Context, file File) (FileAttributes, error) {
	session, id, err := uimReadTarget(file)
	if err != nil {
		return FileAttributes{}, err
	}
	resp, err := Call(ctx, c, &uim.GetFileAttributesRequest{SessionInformation: session, FileID: id})
	if err != nil {
		return FileAttributes{}, err
	}
	if err := checkFileResult(resp.IndicationToken, resp.CardResult); err != nil {
		return FileAttributes{}, err
	}
	attrs := resp.FileAttributes
	if attrs == nil {
		return FileAttributes{}, errors.New("reading file attributes: attributes TLV missing")
	}
	return FileAttributes{
		FileSize:      attrs.FileSize,
		FileID:        attrs.FileID,
		RecordSize:    attrs.RecSize,
		RecordCount:   attrs.RecCount,
		FileType:      fileTypeToSIMFileType(attrs.FileType),
		FileStructure: fileTypeToSIMFileStructure(attrs.FileType),
		ReadSecurity: UIMFileSecurity{
			Logic:      UIMSecurityAttributeLogic(attrs.SecRead),
			Attributes: UIMSecurityAttribute(attrs.SecReadMask),
		},
		WriteSecurity: UIMFileSecurity{
			Logic:      UIMSecurityAttributeLogic(attrs.SecWrite),
			Attributes: UIMSecurityAttribute(attrs.SecWriteMask),
		},
		IncreaseSecurity: UIMFileSecurity{
			Logic:      UIMSecurityAttributeLogic(attrs.SecIncrease),
			Attributes: UIMSecurityAttribute(attrs.SecIncreaseMask),
		},
		DeactivateSecurity: UIMFileSecurity{
			Logic:      UIMSecurityAttributeLogic(attrs.SecDeactivate),
			Attributes: UIMSecurityAttribute(attrs.SecDeactivateMask),
		},
		ActivateSecurity: UIMFileSecurity{
			Logic:      UIMSecurityAttributeLogic(attrs.SecActivate),
			Attributes: UIMSecurityAttribute(attrs.SecActivateMask),
		},
		Raw: attrs.RawValue,
	}, nil
}

func (c *Client) ReadTransparent(ctx context.Context, req TransparentRead) ([]byte, error) {
	result, err := c.ReadTransparentResult(ctx, req)
	if err != nil {
		return nil, err
	}
	return result.Data, nil
}

// ReadTransparentResult reads a transparent file and reports whether the modem encrypted it.
func (c *Client) ReadTransparentResult(ctx context.Context, req TransparentRead) (UIMTransparentReadResult, error) {
	length := req.Length
	if length == 0 {
		attrs, err := c.FileAttributes(ctx, req.File)
		if err != nil {
			return UIMTransparentReadResult{}, err
		}
		if attrs.FileStructure != FileStructureTransparent {
			return UIMTransparentReadResult{}, errors.New("reading transparent file: unexpected file structure")
		}
		if req.Offset > attrs.FileSize {
			return UIMTransparentReadResult{}, errors.New("reading transparent file: offset exceeds file size")
		}
		length = attrs.FileSize - req.Offset
	}

	session, file, err := uimReadTarget(req.File)
	if err != nil {
		return UIMTransparentReadResult{}, err
	}
	read := uim.ReadTransparentRequest{
		SessionInformation: session,
		FileID:             file,
		ReadTransparent:    uim.ReadTransparentType{Offset: req.Offset, Length: length},
	}
	if req.EncryptData {
		read.Encryption = new(uint8(1))
	}
	fields, err := read.MarshalTLVs()
	if err != nil {
		return UIMTransparentReadResult{}, err
	}
	result, err := c.uimTransfer(ctx, uim.MessageReadTransparent, []tlv.TLVs{fields})
	if err != nil {
		return UIMTransparentReadResult{}, fmt.Errorf("reading transparent file: %w", err)
	}
	return result, nil
}

// ReadBERTLV retrieves a tagged data object from a BER-TLV elementary file.
func (c *Client) ReadBERTLV(ctx context.Context, file File, tag uint32) ([]byte, error) {
	session, target, err := uimReadTarget(file)
	if err != nil {
		return nil, err
	}
	read := uim.ReadBERTLVRequest{SessionInformation: session, FileID: target, Tag: tag}
	fields, err := read.MarshalTLVs()
	if err != nil {
		return nil, err
	}
	result, err := c.uimTransfer(ctx, uim.MessageReadBERTLV, []tlv.TLVs{fields})
	if err != nil {
		return nil, fmt.Errorf("reading BER-TLV file: %w", err)
	}
	return result.Data, nil
}

func uimReadTarget(file File) (uim.SessionInformationType, uim.FileIDType, error) {
	id, path, err := splitFilePath(file.Path)
	if err != nil {
		return uim.SessionInformationType{}, uim.FileIDType{}, err
	}
	session := uim.SessionInformationType{SessionType: file.Session, AID: file.AID}
	return session, uim.FileIDType{FileID: id, Path: path}, nil
}

func (c *Client) ReadRecord(ctx context.Context, req RecordRead) ([]byte, error) {
	req.LastRecord = 0
	records, err := c.ReadRecords(ctx, req)
	if err != nil {
		return nil, err
	}
	return records[0], nil
}

// ReadRecords reads a contiguous range from a linear-fixed or cyclic file.
func (c *Client) ReadRecords(ctx context.Context, req RecordRead) ([][]byte, error) {
	if req.Record == 0 {
		return nil, errors.New("reading record file: record number is zero")
	}
	if req.LastRecord != 0 && req.LastRecord < req.Record {
		return nil, errors.New("reading record file: last record precedes first record")
	}

	length := req.Length
	if length == 0 {
		attrs, err := c.FileAttributes(ctx, req.File)
		if err != nil {
			return nil, err
		}
		if attrs.FileStructure != FileStructureLinearFixed && attrs.FileStructure != FileStructureCyclic {
			return nil, errors.New("reading record file: unexpected file structure")
		}
		length = attrs.RecordSize
	}

	session, id, err := uimReadTarget(req.File)
	if err != nil {
		return nil, err
	}
	cmd := uim.ReadRecordRequest{
		SessionInformation: session,
		FileID:             id,
		ReadRecord:         uim.ReadRecordType{Record: req.Record, Length: length},
	}
	if req.LastRecord != 0 {
		cmd.LastRecord = &req.LastRecord
	}
	response, err := Call(ctx, c, &cmd)
	if err != nil {
		return nil, err
	}
	if err := checkFileResult(response.IndicationToken, response.CardResult); err != nil {
		return nil, err
	}
	if response.ReadResult == nil {
		return nil, errors.New("reading record file: read result TLV missing")
	}
	first := response.ReadResult.Content
	records := [][]byte{first}
	if response.AdditionalReadResult == nil {
		if req.LastRecord != 0 && req.LastRecord != req.Record {
			return nil, errors.New("reading record file: additional read result TLV missing")
		}
		return records, nil
	}
	additional := response.AdditionalReadResult.AdditionalRecord
	if len(first) == 0 || len(additional)%len(first) != 0 {
		return nil, errors.New("reading record file: additional data does not contain whole records")
	}
	for len(additional) > 0 {
		records = append(records, slices.Clone(additional[:len(first)]))
		additional = additional[len(first):]
	}
	if req.LastRecord != 0 && len(records) != int(req.LastRecord-req.Record)+1 {
		return nil, fmt.Errorf("reading record file: record count %d, want %d", len(records), int(req.LastRecord-req.Record)+1)
	}
	return records, nil
}

func (c *Client) WriteRecord(ctx context.Context, req RecordWrite) error {
	if req.Record == 0 {
		return errors.New("writing record file: record number is zero")
	}
	if len(req.Data) > uim.ContentRecordMax {
		return fmt.Errorf("writing record file: content length %d exceeds QMI UIM limit %d", len(req.Data), uim.ContentRecordMax)
	}

	session, id, err := uimReadTarget(req.File)
	if err != nil {
		return err
	}
	resp, err := Call(ctx, c, &uim.WriteRecordRequest{
		SessionInformation: session, FileID: id,
		WriteRecord: uim.WriteRecordType{Record: req.Record, Data: req.Data},
	})
	if err != nil {
		return err
	}
	return checkFileResult(resp.IndicationToken, resp.CardResult)
}

// WriteTransparent writes bytes at an offset in a transparent elementary file.
func (c *Client) WriteTransparent(ctx context.Context, req TransparentWrite) error {
	if len(req.Data) == 0 {
		return errors.New("writing transparent file: content is empty")
	}
	if len(req.Data) > uim.ContentTransparentMax {
		return fmt.Errorf("writing transparent file: content length %d exceeds QMI UIM limit %d", len(req.Data), uim.ContentTransparentMax)
	}
	session, id, err := uimReadTarget(req.File)
	if err != nil {
		return err
	}
	resp, err := Call(ctx, c, &uim.WriteTransparentRequest{
		SessionInformation: session, FileID: id,
		WriteTransparent: uim.WriteTransparentType{Offset: req.Offset, Data: req.Data},
	})
	if err != nil {
		return err
	}
	return checkFileResult(resp.IndicationToken, resp.CardResult)
}

func checkFileResult(token *uint32, card *uim.CardResultType) error {
	if token != nil {
		return errors.New("response indication is not supported")
	}
	return checkCard(card)
}

func fileTypeToSIMFileStructure(fileType uim.FileType) FileStructure {
	switch fileType {
	case uim.FileTypeTransparent:
		return FileStructureTransparent
	case uim.FileTypeLinearFixed:
		return FileStructureLinearFixed
	case uim.FileTypeCyclic:
		return FileStructureCyclic
	default:
		return 0
	}
}

func fileTypeToSIMFileType(fileType uim.FileType) FileType {
	switch fileType {
	case uim.FileTypeTransparent, uim.FileTypeCyclic, uim.FileTypeLinearFixed:
		return FileTypeWorkingEF
	case uim.FileTypeDedicatedFile, uim.FileTypeMasterFile:
		return FileTypeDFOrADF
	default:
		return FileType(fileType)
	}
}

func validateUIMAIDLength(aid []byte) error {
	if len(aid) > uim.AIDMax {
		return fmt.Errorf("AID length %d exceeds %d", len(aid), uim.AIDMax)
	}
	return nil
}

func splitFilePath(path []byte) (uint16, []byte, error) {
	if len(path) < 2 || len(path)%2 != 0 {
		return 0, nil, fmt.Errorf("encoding SIM path %X: path length must be an even number of bytes", path)
	}

	fileID := binary.BigEndian.Uint16(path[len(path)-2:])
	filePath := make([]byte, 0, len(path)-2)
	for i := 0; i < len(path)-2; i += 2 {
		filePath = append(filePath, path[i+1], path[i])
	}
	return fileID, filePath, nil
}
