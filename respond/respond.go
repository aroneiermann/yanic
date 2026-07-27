package respond

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"

	"github.com/bdlm/log"
	"github.com/tidwall/gjson"

	"github.com/FreifunkBremen/yanic/data"
)

const (
	// default multicast group used by announced
	MulticastAddressDefault = "ff05:0:0:0:0:0:2:1001"

	// default udp port used by announced
	PortDefault = 1001

	// maximum receivable size
	MaxDataGramSize = 8192
)

// frameHeaderSize is the size of the length prefix of a respondd frame
// on stream connections (e.g. TCP) between yanic instances
const frameHeaderSize = 4

// WriteFrame writes a raw respondd package as a length-prefixed frame to a
// stream connection (e.g. TCP). Stream connections have no message boundaries,
// so each package is prefixed with its size as big endian uint32.
func WriteFrame(w io.Writer, raw []byte) error {
	if len(raw) > MaxDataGramSize {
		return fmt.Errorf("frame of %d bytes exceeds maximum of %d bytes", len(raw), MaxDataGramSize)
	}
	header := make([]byte, frameHeaderSize)
	binary.BigEndian.PutUint32(header, uint32(len(raw)))
	if _, err := w.Write(header); err != nil {
		return err
	}
	_, err := w.Write(raw)
	return err
}

// ReadFrame reads a length-prefixed respondd frame written by WriteFrame
// from a stream connection (e.g. TCP)
func ReadFrame(r io.Reader) ([]byte, error) {
	header := make([]byte, frameHeaderSize)
	if _, err := io.ReadFull(r, header); err != nil {
		return nil, err
	}
	size := binary.BigEndian.Uint32(header)
	if size == 0 || size > MaxDataGramSize {
		return nil, fmt.Errorf("invalid frame size: %d", size)
	}
	raw := make([]byte, size)
	if _, err := io.ReadFull(r, raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// Response of the respond request
type Response struct {
	Address *net.UDPAddr
	Raw     []byte
}

func NewRespone(res *data.ResponseData, addr *net.UDPAddr) (*Response, error) {
	buf := new(bytes.Buffer)
	flater, err := flate.NewWriter(buf, flate.BestCompression)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err := flater.Close(); err != nil {
			log.WithError(err).Error("failed to close compression")
		}
	}()

	if err = json.NewEncoder(flater).Encode(res); err != nil {
		return nil, err
	}

	err = flater.Flush()

	return &Response{
		Raw:     buf.Bytes(),
		Address: addr,
	}, err
}

func (res *Response) parse(customFields []CustomFieldConfig) (*data.ResponseData, error) {
	// Deflate
	deflater := flate.NewReader(bytes.NewReader(res.Raw))
	defer func() {
		if err := deflater.Close(); err != nil {
			log.WithError(err).Error("failed to close uncompression")
		}
	}()
	jsonData, err := io.ReadAll(deflater)
	if err != nil && err != io.ErrUnexpectedEOF {
		return nil, err
	}

	// Unmarshal
	rdata := &data.ResponseData{}
	err = json.Unmarshal(jsonData, rdata)

	rdata.CustomFields = make(map[string]interface{})
	if !gjson.Valid(string(jsonData)) {
		log.WithField("jsonData", jsonData).Info("JSON data is invalid")
	} else {
		jsonParsed := gjson.Parse(string(jsonData))
		for _, customField := range customFields {
			field := jsonParsed.Get(customField.Path)
			if field.Exists() {
				rdata.CustomFields[customField.Name] = field.String()
			}
		}
	}

	return rdata, err
}
