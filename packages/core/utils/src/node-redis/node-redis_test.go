package noderedis

import (
	"testing"
	"time"
)

// The expectations come from RedisClient.parseOptions of node-redis 6.
func TestResolveLikeNodeRedis(t *testing.T) {
	cases := []struct {
		url     string
		options map[string]any
		want    Options
		err     string
	}{
		{url: "redis://localhost:6379", want: Options{Host: "localhost", Port: 6379}},
		{url: "rediss://u%40x:p%3Aw@host.example:6380/3", want: Options{Host: "host.example", Port: 6380, TLS: true, Username: "u@x", Password: "p:w", Database: 3}},
		{url: "redis://:secret@h", options: map[string]any{"database": 5.0, "socket": map[string]any{"connectTimeout": 1000.0}},
			want: Options{Host: "h", Port: 6379, Password: "secret", Database: 5, ConnectTimeout: time.Second}},
		{url: "redis://h/x", err: "Invalid pathname"},
		{url: "http://h", err: "Protocol - http: - is not a valid Redis protocol. Expected redis: or rediss:"},
		{url: "redis://[::1]:7000", want: Options{Host: "::1", Port: 7000}},
		{url: "unix:///tmp/redis.sock?db=2", want: Options{Host: "localhost", Port: 6379, Path: "/tmp/redis.sock", Database: 2}},
		{url: "redis://h", options: map[string]any{"socket": map[string]any{"tls": true}}, err: "tls socket option is set to true which is mismatch with protocol or the URL redis://h passed"},
		// the credentials of the URL replace those of the options
		{url: "redis://user@h", options: map[string]any{"password": "opt", "username": "o"}, want: Options{Host: "h", Port: 6379, Username: "user"}},
		{url: "redis://h", options: map[string]any{"password": "opt", "username": "o"}, want: Options{Host: "h", Port: 6379, Username: "o", Password: "opt"}},
		// a 0 database in the URL keeps the database of the options
		{url: "redis://h/0", options: map[string]any{"database": 4.0}, want: Options{Host: "h", Port: 6379, Database: 4}},
		{url: "redis://h", options: map[string]any{"name": "medusa", "commandOptions": map[string]any{"timeout": 60000.0}, "RESP": 2.0},
			want: Options{Host: "h", Port: 6379, Name: "medusa", RESP: 2, CommandTimeout: time.Minute}},
	}
	for _, c := range cases {
		got, err := Resolve(c.url, c.options)
		if c.err != "" {
			if err == nil || err.Error() != c.err {
				t.Errorf("%s: error %v, want %q", c.url, err, c.err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.url, err)
			continue
		}
		want := c.want
		if want.ConnectTimeout == 0 {
			want.ConnectTimeout = 5 * time.Second
		}
		if want.CommandTimeout == 0 {
			want.CommandTimeout = 5 * time.Second
		}
		if want.RESP == 0 {
			want.RESP = 3
		}
		want.KeepAlive, want.KeepAliveInitialDelay, want.NoDelay = true, 30*time.Second, true
		if want.TLS {
			want.TLSOptions.RejectUnauthorized = true
		}
		if got != want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.url, got, want)
		}
	}
}
