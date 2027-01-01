package qcom

import (
	"context"
	"errors"
	"fmt"

	"github.com/damonto/wwan-go/qcom/idl/uim"
	"github.com/damonto/wwan-go/qcom/tlv"
)

// uimTransfer keeps one UIM CID and one cancellation scope across request
// fragments and the final response. The transport queues indications even if
// the modem sends them before the response containing their token.
func (c *Client) uimTransfer(ctx context.Context, id MessageID, requests []tlv.TLVs) (UIMTransparentReadResult, error) {
	var result UIMTransparentReadResult
	unlock, err := c.lockService(ctx, uim.Service)
	if err != nil {
		return result, err
	}
	defer unlock()
	binding, err := c.bindLocked(ctx, uim.Service)
	if err != nil {
		return result, err
	}
	ctx, finish, err := c.beginRequest(ctx, true)
	if err != nil {
		return result, err
	}
	defer finish()
	ctx, cancel := context.WithTimeout(ctx, DefaultRequestTimeout)
	defer cancel()

	indID := id
	switch id {
	case uim.MessageReadTransparent:
		indID = uim.MessageReadTransparentLong
	case uim.MessageReadBERTLV:
		indID = uim.MessageReadBERTLVLong
	}
	var chunks <-chan Indication
	if _, ok := c.transport.(IndicationTransport); ok || binding.socket != nil {
		chunks, err = c.indicationsLocked(ctx, binding, indID)
		if err != nil {
			return result, fmt.Errorf("subscribing to UIM response chunks: %w", err)
		}
	}
	var resp Response
	for i, fields := range requests {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		resp, err = c.transactLocked(ctx, Request{
			Service: uim.Service, ClientID: binding.cid, TransactionID: c.nextTransactionID(uim.Service),
			MessageID: id, TLVs: fields, Timeout: DefaultRequestTimeout,
		}, binding.socket)
		if err != nil {
			return result, err
		}
		if i < len(requests)-1 {
			if err := resultOK(resp); err != nil {
				return result, fmt.Errorf("APDU fragment %d: %w", i, err)
			}
			var part uim.SendAPDUResponse
			if err := part.UnmarshalTLVs(resp.TLVs); err != nil {
				return result, err
			}
			if part.APDU != nil || part.LongResponse != nil {
				return result, errors.New("unexpected APDU response before final fragment")
			}
		}
	}
	c.mu.Unlock()
	defer c.mu.Lock()
	return decodeUIMTransfer(ctx, id, resp, chunks)
}

func decodeUIMTransfer(ctx context.Context, id MessageID, resp Response, chunks <-chan Indication) (UIMTransparentReadResult, error) {
	var result UIMTransparentReadResult
	err := resultOK(resp)
	if err != nil && !errors.Is(err, QMIErrorInsufficientResources) {
		return result, err
	}
	if id == uim.MessageSendAPDU {
		var raw uim.SendAPDUResponse
		if decodeErr := raw.UnmarshalTLVs(resp.TLVs); decodeErr != nil {
			return result, errors.Join(err, decodeErr)
		}
		if raw.APDU != nil && err == nil {
			result.Data = *raw.APDU
			return result, nil
		}
		if header := raw.LongResponse; header != nil {
			if header.TotalLength == 0 {
				return result, errors.New("invalid long APDU response header")
			}
			return readUIMChunks(ctx, chunks, id, header.Token, int(header.TotalLength))
		}
		if err != nil {
			return result, err
		}
		return result, errors.New("response TLV missing")
	}
	var token, indication *uint32
	var size *uint32
	switch id {
	case uim.MessageReadTransparent:
		var raw uim.ReadTransparentResponse
		if decodeErr := raw.UnmarshalTLVs(resp.TLVs); decodeErr != nil {
			return result, errors.Join(err, decodeErr)
		}
		if e := checkCard(raw.CardResult); e != nil {
			return result, e
		}
		token, indication = raw.LongDataToken, raw.IndicationToken
		if raw.FileLength != nil {
			size = new(uint32(*raw.FileLength))
		}
		if raw.ReadResult != nil {
			result.Data = raw.ReadResult.Content
		}
		if err == nil {
			if flagErr := result.readEncryption(raw.Encryption); flagErr != nil {
				return UIMTransparentReadResult{}, flagErr
			}
		}
	case uim.MessageReadBERTLV:
		var raw uim.ReadBERTLVResponse
		if decodeErr := raw.UnmarshalTLVs(resp.TLVs); decodeErr != nil {
			return result, errors.Join(err, decodeErr)
		}
		if e := checkCard(raw.CardResult); e != nil {
			return result, e
		}
		token, indication, size = raw.LongDataToken, raw.IndicationToken, raw.FileLength
		if raw.ReadResult != nil {
			result.Data = raw.ReadResult.Content
		}
	default:
		return result, fmt.Errorf("unknown UIM transfer message %#x", id)
	}
	if err != nil {
		if token == nil {
			return UIMTransparentReadResult{}, err
		}
		var total int
		if size != nil {
			// BER-TLV reports a 32-bit size but its chunk header only has 16 bits.
			if *size == 0 || *size > 0xffff {
				return UIMTransparentReadResult{}, fmt.Errorf("invalid file transfer length %d: %w", *size, err)
			}
			total = int(*size)
		}
		return readUIMChunks(ctx, chunks, id, *token, total)
	}
	if indication != nil {
		return UIMTransparentReadResult{}, errors.New("response indication is not supported")
	}
	if result.Data == nil {
		return UIMTransparentReadResult{}, errors.New("read result TLV missing")
	}
	return result, nil
}

func (r *UIMTransparentReadResult) readEncryption(flag *uint8) error {
	if flag == nil {
		return nil
	}
	if *flag > 1 {
		return fmt.Errorf("invalid encrypted-data flag %d", *flag)
	}
	encrypted := *flag != 0
	if r.EncryptedKnown && r.Encrypted != encrypted {
		return errors.New("inconsistent UIM encryption flags")
	}
	r.Encrypted, r.EncryptedKnown = encrypted, true
	return nil
}

type uimChunk struct {
	token  uint32
	size   int
	offset int
	data   []byte
}

func (r *UIMTransparentReadResult) decodeChunk(id MessageID, token uint32, fields tlv.TLVs) (uimChunk, error) {
	switch id {
	case uim.MessageSendAPDU:
		var ind uim.SendAPDUIndication
		if err := ind.UnmarshalTLVs(fields); err != nil {
			return uimChunk{}, err
		}
		v := ind.LongResponseChunk
		return uimChunk{v.Token, int(v.TotalLength), int(v.Offset), v.APDU}, nil
	case uim.MessageReadTransparent:
		var ind uim.ReadTransparentLongIndication
		if err := ind.UnmarshalTLVs(fields); err != nil {
			return uimChunk{}, err
		}
		v := ind.LongResponseChunk
		if v.LongDataToken != token {
			return uimChunk{token: v.LongDataToken}, nil
		}
		if err := checkCard(ind.CardResult); err != nil {
			return uimChunk{}, err
		}
		return uimChunk{v.LongDataToken, int(v.TotalLength), int(v.Offset), v.ReadResult.Content}, r.readEncryption(ind.Encryption)
	case uim.MessageReadBERTLV:
		var ind uim.ReadBERTLVLongIndication
		if err := ind.UnmarshalTLVs(fields); err != nil {
			return uimChunk{}, err
		}
		v := ind.LongResponseChunk
		if v.LongDataToken != token {
			return uimChunk{token: v.LongDataToken}, nil
		}
		if err := checkCard(ind.CardResult); err != nil {
			return uimChunk{}, err
		}
		return uimChunk{v.LongDataToken, int(v.TotalLength), int(v.Offset), v.ReadResult.Content}, nil
	default:
		return uimChunk{}, fmt.Errorf("unknown UIM chunk message %#x", id)
	}
}

// Qualcomm UIM v01 0x5A uses the same token, total, offset and 16-bit
// content length layout for long APDU, transparent and BER-TLV indications.
// File transfers announce the total in the first matching chunk.
func readUIMChunks(ctx context.Context, chunks <-chan Indication, id MessageID, token uint32, total int) (UIMTransparentReadResult, error) {
	var result UIMTransparentReadResult
	if chunks == nil {
		return result, fmt.Errorf("long response is not supported by transport: %w", QMIErrorInsufficientResources)
	}
	var data []byte
	var seen []bool
	received := 0
	for {
		var ind Indication
		select {
		case <-ctx.Done():
			return UIMTransparentReadResult{}, ctx.Err()
		case msg, ok := <-chunks:
			if !ok {
				if err := ctx.Err(); err != nil {
					return UIMTransparentReadResult{}, err
				}
				return UIMTransparentReadResult{}, errors.New("UIM response stream closed before completion")
			}
			ind = msg
		}
		next := result
		chunk, err := next.decodeChunk(id, token, ind.TLVs)
		if err != nil {
			return UIMTransparentReadResult{}, err
		}
		if chunk.token != token {
			continue
		}
		result = next
		if total == 0 {
			total = chunk.size
		}
		offset, n := chunk.offset, len(chunk.data)
		if chunk.size != total || n == 0 || offset+n > total {
			return UIMTransparentReadResult{}, fmt.Errorf("invalid UIM chunk: total %d, offset %d, length %d", chunk.size, offset, n)
		}
		if data == nil {
			data = make([]byte, total)
			seen = make([]bool, total)
		}
		for i := offset; i < offset+n; i++ {
			if seen[i] {
				return UIMTransparentReadResult{}, errors.New("overlapping UIM response chunks")
			}
			seen[i] = true
		}
		copy(data[offset:], chunk.data)
		received += n
		if received == total {
			result.Data = data
			return result, nil
		}
	}
}
