package respondd

/**
 * This database type is for injecting into another yanic instance.
 */
import (
	"bytes"
	"compress/flate"
	"encoding/json"
	"net"
	"sync"
	"time"

	"github.com/bdlm/log"

	"github.com/FreifunkBremen/yanic/data"
	"github.com/FreifunkBremen/yanic/database"
	"github.com/FreifunkBremen/yanic/respond"
	"github.com/FreifunkBremen/yanic/runtime"
)

type Connection struct {
	database.Connection
	config  Config
	conn    net.Conn
	connMux sync.Mutex
}

type Config map[string]interface{}

func (c Config) Type() string {
	return c["type"].(string)
}

func (c Config) Address() string {
	return c["address"].(string)
}

// Streamed returns true if the network type is stream-oriented and therefore
// needs framing of the respondd packages (see respond.WriteFrame)
func (c Config) Streamed() bool {
	switch c.Type() {
	case "tcp", "tcp4", "tcp6", "unix":
		return true
	}
	return false
}

var logger *log.Entry

func init() {
	database.RegisterAdapter("respondd", Connect)
	logger = log.WithField("type", "database-yanic")
}

func Connect(configuration map[string]interface{}) (database.Connection, error) {
	config := Config(configuration)

	conn, err := net.Dial(config.Type(), config.Address())
	if err != nil {
		return nil, err
	}

	return &Connection{conn: conn, config: config}, nil
}

func (conn *Connection) InsertNode(node *runtime.Node) {
	res := &data.ResponseData{
		Nodeinfo:   node.Nodeinfo,
		Statistics: node.Statistics,
		Neighbours: node.Neighbours,
	}

	buf := new(bytes.Buffer)
	flater, err := flate.NewWriter(buf, flate.BestCompression)
	if err != nil {
		logger.WithError(err).Error("could not create flater")
		return
	}
	err = json.NewEncoder(flater).Encode(res)
	if err != nil {
		nodeid := "unknown"
		if node.Nodeinfo != nil && node.Nodeinfo.NodeID != "" {
			nodeid = node.Nodeinfo.NodeID
		}
		logger.WithError(err).WithField("node_id", nodeid).Error("could not encode node")
		return
	}
	if err := flater.Close(); err != nil {
		logger.WithError(err).Error("could not compress")
		return
	}

	if err := conn.send(buf.Bytes()); err != nil {
		logger.WithError(err).Error("could not send")
	}
}

// send transmits a compressed respondd package. On stream connections (e.g.
// TCP) the package is framed and a broken connection is dialed again on the
// next call (e.g. after a restart of the remote yanic instance).
func (conn *Connection) send(raw []byte) error {
	conn.connMux.Lock()
	defer conn.connMux.Unlock()

	if conn.conn == nil {
		c, err := net.Dial(conn.config.Type(), conn.config.Address())
		if err != nil {
			return err
		}
		conn.conn = c
	}

	var err error
	if conn.config.Streamed() {
		err = respond.WriteFrame(conn.conn, raw)
	} else {
		_, err = conn.conn.Write(raw)
	}

	if err != nil && conn.config.Streamed() {
		// drop broken connection, redial on next send
		if errClose := conn.conn.Close(); errClose != nil {
			logger.WithError(errClose).Error("could not close broken connection")
		}
		conn.conn = nil
	}
	return err
}

func (conn *Connection) InsertLink(link *runtime.Link, time time.Time) {
}

func (conn *Connection) InsertGlobals(stats *runtime.GlobalStats, time time.Time, site string, domain string) {
}

func (conn *Connection) PruneNodes(deleteAfter time.Duration) {
}

func (conn *Connection) Close() {
	conn.connMux.Lock()
	defer conn.connMux.Unlock()
	if conn.conn == nil {
		return
	}
	if err := conn.conn.Close(); err != nil {
		logger.WithError(err).Error("cound not close socket")
	}
	conn.conn = nil
}
