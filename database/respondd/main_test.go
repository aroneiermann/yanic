package respondd

import (
	"bytes"
	"compress/flate"
	"encoding/json"
	"io"
	"net"
	"testing"
	"time"

	"github.com/FreifunkBremen/yanic/data"
	"github.com/FreifunkBremen/yanic/respond"
	"github.com/FreifunkBremen/yanic/runtime"
	"github.com/stretchr/testify/assert"
)

func TestStart(t *testing.T) {
	assert := assert.New(t)

	conn, err := Connect(map[string]interface{}{
		"type":    "udp6",
		"address": "fasfs",
	})
	assert.Nil(conn)
	assert.Error(err)

	conn, err = Connect(map[string]interface{}{
		"type":    "udp",
		"address": "localhost:11001",
	})
	assert.NoError(err)

	conn.InsertNode(&runtime.Node{
		Nodeinfo: &data.Nodeinfo{
			NodeID:   "73deadbeaf13",
			Hostname: "inject-test",
			Network: data.Network{
				Mac:       "73:de:ad:be:af:13",
				Addresses: []string{"a", "b"},
			},
		},
		Statistics: &data.Statistics{
			NodeID: "73deadbeaf13",
			Clients: data.Clients{
				Total:  1000,
				Wifi:   500,
				Wifi24: 100,
				Wifi5:  300,
			},
		},
	})

	conn.Close()

}

func TestStartTCP(t *testing.T) {
	assert := assert.New(t)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NoError(err)
	defer listener.Close()

	conn, err := Connect(map[string]interface{}{
		"type":    "tcp",
		"address": listener.Addr().String(),
	})
	assert.NoError(err)

	server, err := listener.Accept()
	assert.NoError(err)

	node := &runtime.Node{
		Nodeinfo: &data.Nodeinfo{
			NodeID:   "73deadbeaf13",
			Hostname: "inject-test",
		},
	}
	conn.InsertNode(node)

	// receive the framed package and verify its content
	raw, err := respond.ReadFrame(server)
	assert.NoError(err)

	deflater := flate.NewReader(bytes.NewReader(raw))
	jsonData, err := io.ReadAll(deflater)
	assert.NoError(err)

	res := &data.ResponseData{}
	assert.NoError(json.Unmarshal(jsonData, res))
	assert.Equal("73deadbeaf13", res.Nodeinfo.NodeID)

	// break the connection and expect the sender to dial again
	assert.NoError(server.Close())

	accepted := make(chan net.Conn, 1)
	go func() {
		if c, err := listener.Accept(); err == nil {
			accepted <- c
		}
	}()

	var server2 net.Conn
	for i := 0; i < 100 && server2 == nil; i++ {
		conn.InsertNode(node)
		select {
		case server2 = <-accepted:
		case <-time.After(time.Millisecond * 50):
		}
	}
	if !assert.NotNil(server2, "sender did not reconnect") {
		return
	}

	raw, err = respond.ReadFrame(server2)
	assert.NoError(err)
	assert.NotNil(raw)

	conn.Close()
}
