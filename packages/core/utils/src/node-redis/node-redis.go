// Package noderedis resolves connection options the way node-redis (the
// "redis" package, version 6) does for createClient({ ...options, url }) and
// builds the matching go-redis client, so that a Go server connects to the
// same Redis server and database as an upstream Node server given the same
// redisUrl and redisOptions (projectConfig.redisOptions, the options of the
// session store client).
package noderedis

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// Options are the resolved node-redis client options that go-redis can
// honour. Function-valued options (socket.reconnectStrategy,
// credentialsProvider, ...) cannot be written in a config file; the
// reconnect strategy of defineConfig (exponential from 50 ms up to 4 s) is
// applied as the go-redis retry backoff. Options without a go-redis
// counterpart (disableOfflineQueue, pingInterval, clientInfoTag,
// commandsQueueMaxLength, ...) are ignored: go-redis dials on demand.
type Options struct {
	// Host and Port (socket.host, socket.port; defaults localhost:6379) or
	// Path (socket.path, a unix socket).
	Host string
	Port int
	Path string
	// TLS mirrors socket.tls (rediss: URLs); the tls.connect options of the
	// socket object are kept in TLSOptions.
	TLS        bool
	TLSOptions TLSOptions
	// Username and Password are the credentials sent with HELLO (RESP 3) or
	// AUTH (RESP 2); the credentials of the URL win over the options.
	Username string
	Password string
	// Database mirrors database (SELECT when not 0).
	Database int
	// Name mirrors name (CLIENT SETNAME).
	Name string
	// RESP is the protocol version (node-redis default 3).
	RESP int
	// ReadOnly mirrors readonly (READONLY on connect).
	ReadOnly          bool
	DisableClientInfo bool
	// ConnectTimeout mirrors socket.connectTimeout (default 5000 ms).
	ConnectTimeout time.Duration
	// KeepAlive mirrors socket.keepAlive (default true) and
	// socket.keepAliveInitialDelay (default 30000 ms).
	KeepAlive             bool
	KeepAliveInitialDelay time.Duration
	// NoDelay mirrors socket.noDelay (default true).
	NoDelay bool
	// Family mirrors socket.family (4, 6, or 0 for both).
	Family int
	// CommandTimeout mirrors commandOptions.timeout (node-redis default
	// 5000 ms; defineConfig sets 60000 ms for the session client).
	CommandTimeout time.Duration
}

// TLSOptions are the tls.connect options of the socket object that can be
// written in a config file (PEM strings).
type TLSOptions struct {
	ServerName         string
	RejectUnauthorized bool
	CA, Cert, Key      string
}

var unixURLRe = regexp.MustCompile(`^unix://(?:([^:@/]*)(?::([^@/]*))?@)?(/[^?#]*)(?:\?([^#]*))?(?:#.*)?$`)

// parsedURL mirrors the result of RedisClient.parseURL.
type parsedURL struct {
	socket                 map[string]any
	username, password     *string
	database               *float64
	hasCredentialsProvider bool
}

func decodeComponent(s string) (string, error) {
	d, err := url.PathUnescape(s)
	if err != nil {
		return "", fmt.Errorf("URIError: URI malformed")
	}
	return d, nil
}

// ParseURL mirrors RedisClient.parseURL.
func parseURL(raw string) (*parsedURL, error) {
	out := &parsedURL{socket: map[string]any{"tls": false}}
	if strings.HasPrefix(raw, "unix:") {
		m := unixURLRe.FindStringSubmatch(raw)
		if m == nil || m[3] == "/" {
			return nil, errors.New("Invalid unix URL")
		}
		path, err := decodeComponent(m[3])
		if err != nil {
			return nil, err
		}
		out.socket["path"] = path
		if err := out.credentials(m[1], m[2], true); err != nil {
			return nil, err
		}
		if m[4] != "" {
			q, _ := url.ParseQuery(m[4])
			if vals, ok := q["db"]; ok {
				db, ok := jsNumber(vals[0])
				if !ok {
					return nil, errors.New("Invalid db query parameter")
				}
				out.database = &db
			}
		}
		return out, nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("Invalid URL")
	}
	protocol := strings.ToLower(u.Scheme) + ":"
	if protocol != "redis:" && protocol != "rediss:" {
		return nil, fmt.Errorf("Protocol - %s - is not a valid Redis protocol. Expected redis: or rediss:", protocol)
	}
	out.socket["host"] = u.Hostname()
	out.socket["tls"] = protocol == "rediss:"
	if p := u.Port(); p != "" {
		n, _ := strconv.Atoi(p)
		out.socket["port"] = float64(n)
	}
	// url.Parse already decoded the credentials (decodeURIComponent)
	username, password := "", ""
	if u.User != nil {
		username = u.User.Username()
		password, _ = u.User.Password()
	}
	if err := out.credentials(username, password, false); err != nil {
		return nil, err
	}
	if path := u.EscapedPath(); len(path) > 1 {
		db, ok := jsNumber(path[1:])
		if !ok {
			return nil, errors.New("Invalid pathname")
		}
		out.database = &db
	}
	return out, nil
}

func (p *parsedURL) credentials(username, password string, decode bool) error {
	for _, c := range []struct {
		raw string
		dst **string
	}{{username, &p.username}, {password, &p.password}} {
		if c.raw == "" {
			continue
		}
		d := c.raw
		if decode {
			var err error
			if d, err = decodeComponent(c.raw); err != nil {
				return err
			}
		}
		*c.dst = &d
	}
	p.hasCredentialsProvider = username != "" || password != ""
	return nil
}

// jsNumber mirrors Number(s) for the strings of a URL.
func jsNumber(s string) (float64, bool) {
	t := strings.TrimSpace(s)
	if t == "" {
		return 0, true
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil || math.IsNaN(f) {
		return 0, false
	}
	return f, true
}

// Resolve mirrors createClient({ ...options, url }): the options of the URL
// (host, port, tls, credentials, database) win over the options object, a
// socket.tls that contradicts the protocol is an error, then the node-redis
// defaults apply.
func Resolve(redisURL string, options map[string]any) (Options, error) {
	socket := map[string]any{}
	if s, ok := options["socket"].(map[string]any); ok {
		for k, v := range s {
			socket[k] = v
		}
	}
	username, _ := options["username"].(string)
	password, _ := options["password"].(string)
	database := num(options["database"])
	if redisURL != "" {
		parsed, err := parseURL(redisURL)
		if err != nil {
			return Options{}, err
		}
		if tlsOpt, ok := socket["tls"]; ok && tlsOpt != nil && tlsOpt != parsed.socket["tls"] {
			return Options{}, fmt.Errorf("tls socket option is set to %v which is mismatch with protocol or the URL %s passed", tlsOpt, redisURL)
		}
		for k, v := range parsed.socket {
			socket[k] = v
		}
		if parsed.hasCredentialsProvider {
			// the credentials provider of the URL replaces the one built from
			// the options
			username, password = "", ""
			if parsed.username != nil {
				username = *parsed.username
			}
			if parsed.password != nil {
				password = *parsed.password
			}
		}
		// the database of the URL is only selected when not 0
		if parsed.database != nil && *parsed.database != 0 {
			database = int(*parsed.database)
		}
	}
	o := Options{
		Host:                  str(socket["host"]),
		Port:                  6379,
		Path:                  str(socket["path"]),
		TLS:                   socket["tls"] == true,
		Username:              username,
		Password:              password,
		Database:              database,
		Name:                  str(options["name"]),
		RESP:                  3,
		ReadOnly:              options["readonly"] == true,
		DisableClientInfo:     options["disableClientInfo"] == true,
		ConnectTimeout:        5000 * time.Millisecond,
		KeepAlive:             true,
		KeepAliveInitialDelay: 30000 * time.Millisecond,
		NoDelay:               true,
		Family:                num(socket["family"]),
		CommandTimeout:        5000 * time.Millisecond,
	}
	if o.Host == "" {
		o.Host = "localhost"
	}
	if _, ok := socket["port"]; ok {
		o.Port = num(socket["port"])
	}
	if v, ok := options["RESP"]; ok {
		o.RESP = num(v)
	}
	if v, ok := socket["connectTimeout"]; ok && v != nil {
		o.ConnectTimeout = time.Duration(num(v)) * time.Millisecond
	}
	if v, ok := socket["keepAlive"].(bool); ok {
		o.KeepAlive = v
	}
	if v, ok := socket["keepAliveInitialDelay"]; ok && v != nil {
		o.KeepAliveInitialDelay = time.Duration(num(v)) * time.Millisecond
	}
	if v, ok := socket["noDelay"].(bool); ok {
		o.NoDelay = v
	}
	if co, ok := options["commandOptions"].(map[string]any); ok {
		if v, ok := co["timeout"]; ok && v != nil {
			o.CommandTimeout = time.Duration(num(v)) * time.Millisecond
		}
	}
	if o.TLS {
		o.TLSOptions = TLSOptions{
			ServerName:         str(socket["servername"]),
			RejectUnauthorized: socket["rejectUnauthorized"] == nil || socket["rejectUnauthorized"] == true,
			CA:                 pem(socket["ca"]),
			Cert:               pem(socket["cert"]),
			Key:                pem(socket["key"]),
		}
	}
	return o, nil
}

func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	}
	return fmt.Sprint(v)
}

func num(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case string:
		f, _ := jsNumber(x)
		return int(f)
	}
	return 0
}

// pem joins a PEM string or a list of them.
func pem(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		parts := make([]string, 0, len(x))
		for _, p := range x {
			parts = append(parts, str(p))
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

// GoRedisOptions converts the resolved options to go-redis options.
// Commands are bounded by the command timeout through their context (see
// Client.Context), not by socket timeouts, like node-redis.
func (o Options) GoRedisOptions() *redis.Options {
	ro := &redis.Options{
		Username:              o.Username,
		Password:              o.Password,
		DB:                    o.Database,
		ClientName:            o.Name,
		Protocol:              o.RESP,
		DisableIdentity:       o.DisableClientInfo,
		DialTimeout:           o.ConnectTimeout,
		ReadTimeout:           -1,
		WriteTimeout:          -1,
		ContextTimeoutEnabled: true,
		// defineConfig's reconnectStrategy: min(2^retries * 50, 4000) ms
		MinRetryBackoff: 50 * time.Millisecond,
		MaxRetryBackoff: 4000 * time.Millisecond,
	}
	if o.Path != "" {
		ro.Network = "unix"
		ro.Addr = o.Path
	} else {
		ro.Addr = net.JoinHostPort(o.Host, strconv.Itoa(o.Port))
	}
	if o.ReadOnly {
		ro.OnConnect = func(ctx context.Context, cn *redis.Conn) error {
			return cn.ReadOnly(ctx).Err()
		}
	}
	var tlsConfig *tls.Config
	if o.TLS {
		tlsConfig = o.tlsConfig()
		ro.TLSConfig = tlsConfig
	}
	ro.Dialer = o.dialer(tlsConfig)
	return ro
}

func (o Options) tlsConfig() *tls.Config {
	c := &tls.Config{ServerName: o.Host, InsecureSkipVerify: !o.TLSOptions.RejectUnauthorized}
	if o.TLSOptions.ServerName != "" {
		c.ServerName = o.TLSOptions.ServerName
	}
	if o.TLSOptions.CA != "" {
		pool := x509.NewCertPool()
		pool.AppendCertsFromPEM([]byte(o.TLSOptions.CA))
		c.RootCAs = pool
	}
	if o.TLSOptions.Cert != "" && o.TLSOptions.Key != "" {
		if cert, err := tls.X509KeyPair([]byte(o.TLSOptions.Cert), []byte(o.TLSOptions.Key)); err == nil {
			c.Certificates = []tls.Certificate{cert}
		}
	}
	return c
}

// dialer mirrors the socket options: the IP family, TCP keep-alive and
// no-delay.
func (o Options) dialer(tlsConfig *tls.Config) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if network == "tcp" {
			switch o.Family {
			case 4:
				network = "tcp4"
			case 6:
				network = "tcp6"
			}
		}
		d := &net.Dialer{Timeout: o.ConnectTimeout, KeepAlive: -1}
		if o.KeepAlive {
			d.KeepAliveConfig = net.KeepAliveConfig{Enable: true, Idle: o.KeepAliveInitialDelay}
		}
		conn, err := d.DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		if tcp, ok := conn.(*net.TCPConn); ok {
			_ = tcp.SetNoDelay(o.NoDelay)
		}
		if tlsConfig != nil {
			tc := tls.Client(conn, tlsConfig)
			if err := tc.HandshakeContext(ctx); err != nil {
				_ = conn.Close()
				return nil, err
			}
			return tc, nil
		}
		return conn, nil
	}
}

// Client is a go-redis client with the node-redis command timeout.
type Client struct {
	*redis.Client
	CommandTimeout time.Duration
}

// Context returns the context of one command: bounded by the command
// timeout (none when it is 0).
func (c *Client) Context() (context.Context, context.CancelFunc) {
	if c.CommandTimeout <= 0 {
		return context.WithCancel(context.Background())
	}
	return context.WithTimeout(context.Background(), c.CommandTimeout)
}

// New mirrors createClient({ ...options, url }) followed by connect(): the
// client connects in the background (failures are logged by the caller's
// error handler and retried by the next commands).
func New(redisURL string, options map[string]any) (*Client, error) {
	o, err := Resolve(redisURL, options)
	if err != nil {
		return nil, err
	}
	client := redis.NewClient(o.GoRedisOptions())
	return &Client{Client: client, CommandTimeout: o.CommandTimeout}, nil
}
