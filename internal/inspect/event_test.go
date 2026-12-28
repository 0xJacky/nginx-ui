package inspect

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"
)

// datagram builds what nginx sends for a line of fields.
func datagram(t *testing.T, fields map[string]string) []byte {
	t.Helper()
	body, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return append([]byte("<190>Dec 23 10:00:00 "+SyslogTag+": "), body...)
}

func httpLine() map[string]string {
	return map[string]string{
		"v": "1", "k": "http", "ts": "1766484000.123", "id": "abc", "cn": "7", "cr": "2",
		"ra": "203.0.113.9", "rp": "51234", "ru": "", "sa": "10.0.0.1", "sp": "443",
		"sn": "example.com", "h": "example.com", "sc": "https", "m": "POST", "u": "/login",
		"q": "next=%2Fhome&token=abc123", "pr": "HTTP/2.0", "s": "401", "rl": "512",
		"bs": "300", "bb": "120", "rt": "0.250", "ua": "curl/8.0", "rf": "-", "cl": "27",
		"au": "Bearer eyJhbGciOi", "ga": "10.0.0.5:8080, 10.0.0.6:8080", "gs": "502, 401",
		"gt": "0.100, 0.120", "gc": "0.001, 0.002", "gh": "0.090, 0.110", "gk": "-",
		"tp": "TLSv1.3", "tc": "TLS_AES_128_GCM_SHA256", "tn": "example.com", "tr": "r",
		"ta": "h2", "rh:cookie": "session=deadbeef; theme=dark", "rh:x-api-key": "k-1",
		"rh:content-type": "application/json", "sh:location": "/",
		"b": `{"user":"bob","password":"hunter2"}`,
	}
}

func TestDecodeHTTPEvent(t *testing.T) {
	ev, err := Decode(datagram(t, httpLine()), 1024)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Kind != KindHTTP || ev.Status != 401 || ev.Method != "POST" || ev.Host != "example.com" {
		t.Fatalf("unexpected event: %+v", ev)
	}
	if !ev.Time.Equal(time.Unix(1766484000, 123*int64(time.Millisecond))) {
		t.Fatalf("time = %v", ev.Time)
	}
	if ev.AuthScheme != "Bearer" {
		t.Fatalf("auth scheme = %q", ev.AuthScheme)
	}
	if ev.Referer != "" || ev.UpstreamCacheStatus != "" {
		t.Fatal("a dash must read as empty")
	}
	if ev.UpstreamResponseTime < 0.219 || ev.UpstreamResponseTime > 0.221 {
		t.Fatalf("the upstream times of every server tried must add up, got %v", ev.UpstreamResponseTime)
	}
	if !ev.TLSSessionReuse || ev.TLSALPN != "h2" {
		t.Fatalf("tls = %+v", ev)
	}
	if ev.RequestHeaders["x-api-key"] != "k-1" || ev.ResponseHeaders["location"] != "/" {
		t.Fatalf("headers = %v %v", ev.RequestHeaders, ev.ResponseHeaders)
	}
}

func TestDecodeTruncatesTheBody(t *testing.T) {
	ev, err := Decode(datagram(t, httpLine()), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(ev.Body) != 10 || !ev.BodyTruncated {
		t.Fatalf("body = %q truncated=%v", ev.Body, ev.BodyTruncated)
	}
	ev, _ = Decode(datagram(t, httpLine()), 0)
	if ev.Body != "" {
		t.Fatal("a zero limit keeps no body")
	}
}

func TestDecodeTakesTheClientFromTheProxyProtocol(t *testing.T) {
	// A stream server on 443 passes the connection to an http server with
	// the PROXY protocol: nginx sees the stream server as the peer.
	line := httpLine()
	line["ra"], line["rp"] = "127.0.0.1", "40000"
	line["xa"], line["xp"] = "198.51.100.7", "55555"
	ev, err := Decode(datagram(t, line), 0)
	if err != nil {
		t.Fatal(err)
	}
	if ev.RemoteAddr != "198.51.100.7" || ev.RemotePort != 55555 || ev.PeerAddr != "127.0.0.1" || ev.PeerPort != 40000 || !ev.ProxyProtocol {
		t.Fatalf("client %s:%d peer %s:%d", ev.RemoteAddr, ev.RemotePort, ev.PeerAddr, ev.PeerPort)
	}

	// With the realip module set to the PROXY protocol, both are the client.
	line["ra"] = "198.51.100.7"
	ev, _ = Decode(datagram(t, line), 0)
	if ev.RemoteAddr != "198.51.100.7" || ev.PeerAddr != "" || !ev.ProxyProtocol {
		t.Fatalf("client %s peer %q", ev.RemoteAddr, ev.PeerAddr)
	}

	// Without the PROXY protocol the variable is empty.
	ev, _ = Decode(datagram(t, httpLine()), 0)
	if ev.RemoteAddr != "203.0.113.9" || ev.PeerAddr != "" || ev.ProxyProtocol {
		t.Fatalf("client %s peer %q", ev.RemoteAddr, ev.PeerAddr)
	}
}

func TestDecodeStreamEvent(t *testing.T) {
	ev, err := Decode(datagram(t, map[string]string{
		"v": "1", "k": "stream", "ts": "1766484000.5", "cn": "9", "ra": "198.51.100.2",
		"rp": "4000", "sa": "10.0.0.1", "sp": "5432", "pt": "TCP", "s": "200",
		"bs": "1000", "br": "2000", "st": "12.5", "ga": "10.0.0.7:5432",
		"gb": "2000", "gr": "1000", "gc": "0.002", "gf": "0.010", "pn": "db.example.com",
	}), 0)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Kind != KindStream || ev.Transport != "TCP" || ev.Duration != 12.5 || ev.BytesReceived != 2000 || ev.PrereadSNI != "db.example.com" {
		t.Fatalf("unexpected event: %+v", ev)
	}
}

func TestDecodeRejectsForeignMessages(t *testing.T) {
	for _, in := range [][]byte{
		nil,
		[]byte("hello"),
		[]byte("<190>Dec 23 10:00:00 sshd: {}"),
		[]byte("<190>Dec 23 10:00:00 " + SyslogTag + ": not json"),
		[]byte("<190>Dec 23 10:00:00 " + SyslogTag + `: {"v":"99"}`),
	} {
		if _, err := Decode(in, 0); err == nil {
			t.Errorf("accepted %q", in)
		}
	}
}

func TestRedact(t *testing.T) {
	ev, err := Decode(datagram(t, httpLine()), 1024)
	if err != nil {
		t.Fatal(err)
	}
	Redact(ev)
	if ev.Query != "next=%2Fhome&token="+Redacted {
		t.Fatalf("query = %q", ev.Query)
	}
	if ev.RequestHeaders["cookie"] != "session=[8 bytes]; theme=[4 bytes]" {
		t.Fatalf("cookie = %q", ev.RequestHeaders["cookie"])
	}
	if ev.RequestHeaders["x-api-key"] != Redacted {
		t.Fatalf("api key = %q", ev.RequestHeaders["x-api-key"])
	}
	if strings.Contains(ev.Body, "hunter2") || !strings.Contains(ev.Body, `"user":"bob"`) {
		t.Fatalf("body = %q", ev.Body)
	}
}

func TestRedactQueryKeepsPayloads(t *testing.T) {
	in := "id=1%27%20OR%201=1--&Password=x&pass&a=b=c"
	want := "id=1%27%20OR%201=1--&Password=" + Redacted + "&pass&a=b=c"
	if got := RedactQuery(in); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestReceiverDeliversAndCounts(t *testing.T) {
	r, err := Listen("127.0.0.1:0", 1, func() int { return 0 })
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()

	conn, err := net.Dial("udp", r.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	send := func(b []byte) {
		if _, err := conn.Write(b); err != nil {
			t.Fatal(err)
		}
	}
	send([]byte("garbage"))
	send(datagram(t, httpLine()))
	send(datagram(t, httpLine())) // the queue holds one: dropped

	want := ReceiverStats{Received: 3, Malformed: 1, Dropped: 1}
	deadline := time.Now().Add(5 * time.Second)
	for r.Stats() != want && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := r.Stats(); got != want {
		t.Fatalf("stats = %+v", got)
	}
	if ev := <-r.Events(); ev.Status != 401 {
		t.Fatalf("event = %+v", ev)
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, open := <-r.Events(); open {
		t.Fatal("events must be closed after Run")
	}
}

func TestRedactResponseHeaders(t *testing.T) {
	ev := &Event{ResponseHeaders: map[string]string{
		"location":         "https://app.example/cb?code=abc123&state=xyz#access_token=t0k&expires_in=3600",
		"set-cookie":       "sid=s3cret; Path=/; HttpOnly; Secure; SameSite=Lax; theme=dark",
		"x-auth-token":     "abc",
		"content-location": "/download?signature=deadbeef&file=a.zip",
		"content-type":     "text/html",
	}}
	Redact(ev)
	h := ev.ResponseHeaders
	if want := "https://app.example/cb?code=" + Redacted + "&state=xyz#access_token=" + Redacted + "&expires_in=3600"; h["location"] != want {
		t.Fatalf("location = %q", h["location"])
	}
	if want := "sid=[6 bytes]; Path=/; HttpOnly; Secure; SameSite=Lax; theme=[4 bytes]"; h["set-cookie"] != want {
		t.Fatalf("set-cookie = %q", h["set-cookie"])
	}
	if h["x-auth-token"] != Redacted {
		t.Fatalf("token = %q", h["x-auth-token"])
	}
	if h["content-location"] != "/download?signature="+Redacted+"&file=a.zip" {
		t.Fatalf("content-location = %q", h["content-location"])
	}
	if h["content-type"] != "text/html" {
		t.Fatalf("content-type = %q", h["content-type"])
	}
}

func TestRedactJSONBodies(t *testing.T) {
	const json = "application/json"
	for body, want := range map[string]string{
		`{"user":"ann","password":"hunter2"}`:      `{"user":"ann","password":"` + Redacted + `"}`,
		`{"user":"ann","password":1234,"n":5}`:     `{"user":"ann","password":"` + Redacted + `","n":5}`,
		`{"user":"ann","password":"hunt`:           `{"user":"ann","password":"` + Redacted + `"`,
		`{"user":"ann","password":"hun\"ter\`:      `{"user":"ann","password":"` + Redacted + `"`,
		`{"user":"ann","password":"hunter2"},{"x"`: `{"user":"ann","password":"` + Redacted + `"},{"x"`,
		`{"note":"a \"password\": in text"}`:       `{"note":"a \"password\": in text"}`,
	} {
		if got := redactBody(body, json); got != want {
			t.Errorf("redactBody(%s) = %s, want %s", body, got, want)
		}
	}
}

func TestRedactJoinedSetCookies(t *testing.T) {
	for in, want := range map[string]string{
		// Nginx joins the headers of several cookies with a comma.
		"a=1; Path=/, csrf=SECRET; HttpOnly": "a=[1 bytes]; Path=/, csrf=[6 bytes]; HttpOnly",
		"a=1; Secure, csrf=SECRET":           "a=[1 bytes]; Secure, csrf=[6 bytes]",
		// The comma of a date starts no cookie.
		"a=1; Expires=Wed, 09 Jun 2027 10:18:14 GMT; Path=/":        "a=[1 bytes]; Expires=Wed, 09 Jun 2027 10:18:14 GMT; Path=/",
		"a=1; Expires=Wed, 09 Jun 2027 10:18:14 GMT, sid=SECRET":    "a=[1 bytes]; Expires=Wed, 09 Jun 2027 10:18:14 GMT, sid=[6 bytes]",
		"a=1; Expires=Wed, 09 Jun 2027 10:18:14 GMT, SECRET; Path=": "a=[1 bytes]; Expires=Wed, 09 Jun 2027 10:18:14 GMT, [6 bytes]; Path=",
		// A cookie can be named like an attribute, or have no name.
		"path=SECRET; Path=/": "path=[6 bytes]; Path=/",
		"SECRET; HttpOnly":    "[6 bytes]; HttpOnly",
		"":                    "",
	} {
		if got := redactSetCookie(in); got != want {
			t.Errorf("redactSetCookie(%q)\n got %q\nwant %q", in, got, want)
		}
	}
	if got := redactCookie("lang=en; SECRET;"); got != "lang=[2 bytes]; [6 bytes]; " {
		t.Errorf("cookie without a name = %q", got)
	}
}

func TestRedactURLs(t *testing.T) {
	for in, want := range map[string]string{
		"https://bob:hunter2@app.example/x?a=1":    "https://" + Redacted + "@app.example/x?a=1",
		"https://app.example/a@b?x=me@example.com": "https://app.example/a@b?x=me@example.com",
		"/shop;jsessionid=SECRET?item=1":           "/shop;jsessionid=" + Redacted + "?item=1",
		"/#/cb?code=SECRET&x=1":                    "/#/cb?code=" + Redacted + "&x=1",
		// The page to return to carries the token.
		"/login?next=%2Fcb%3Ftoken%3DSECRET&lang=en":   "/login?next=" + Redacted + "&lang=en",
		"/login?next=/cb?a=1%26code%3DSECRET":          "/login?next=" + Redacted,
		"/hook?payload=%7B%22token%22%3A%22SECRET%22}": "/hook?payload=" + Redacted,
		"/login?next=%2Fhome%3Fpage%3D2":               "/login?next=%2Fhome%3Fpage%3D2",
	} {
		if got := redactURL(in); got != want {
			t.Errorf("redactURL(%q)\n got %q\nwant %q", in, got, want)
		}
	}

	if got := redactURL("/cb?token=SECRET"); got != "/cb?token="+Redacted {
		t.Errorf("a query that was encoded into the path = %q", got)
	}

	ev := &Event{
		URI:     "/app;jsessionid=SECRET/page",
		Referer: "https://a.example/?token=SECRET",
		RequestHeaders: map[string]string{
			"x-original-url": "/cb?code=SECRET",
			"accept":         "text/html;q=0.9,*/*;q=0.8",
			"sec-ch-ua":      `"Not?A_Brand";v="99"`,
		},
		ResponseHeaders: map[string]string{
			"link":     `<https://a.example/?foo=1>; rel="next", <https://b.example/?token=SECRET>; rel="prev"`,
			"refresh":  "5; url=/cb?code=SECRET",
			"location": "cb?code=SECRET",
		},
	}
	Redact(ev)
	raw, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "SECRET") {
		t.Errorf("event = %s", raw)
	}
	if h := ev.RequestHeaders; h["accept"] != "text/html;q=0.9,*/*;q=0.8" || h["sec-ch-ua"] != `"Not?A_Brand";v="99"` {
		t.Errorf("headers without a credential changed: %v", h)
	}
	if want := `<https://a.example/?foo=1>; rel="next", <https://b.example/?token=` + Redacted + `>; rel="prev"`; ev.ResponseHeaders["link"] != want {
		t.Errorf("link = %q", ev.ResponseHeaders["link"])
	}
}

func TestRedactBodies(t *testing.T) {
	const (
		form      = "application/x-www-form-urlencoded"
		multipart = "multipart/form-data; boundary=x"
	)
	for _, c := range []struct{ name, contentType, body, want string }{
		{"form", form, "user=ann&password=SECRET", "user=ann&password=" + Redacted},
		// curl -d sends JSON as a form unless told otherwise.
		{"json as a form", form, `{"user":"ann","password":"SECRET"}`, `{"user":"ann","password":"` + Redacted + `"}`},
		{"json without a type", "", `[{"password": "SECRET"}]`, `[{"password": "` + Redacted + `"}]`},
		{"form without a type", "", "password=SECRET", "password=" + Redacted},
		{"nested json", "application/json", `{"secret":{"a":["SECRET",{"b":"SECRET"}]},"n":1}`, `{"secret":"` + Redacted + `","n":1}`},
		{"json array", "application/json", `{"tokens":["SECRET","SECRET`, `{"tokens":"` + Redacted + `"`},
		{"json inner member", "application/json", `{"user":{"name":"ann","password":"SECRET"}}`, `{"user":{"name":"ann","password":"` + Redacted + `"}}`},
		{"json escaped name", "application/json", `{"pass\u0077ord":"SECRET"}`, `{"pass\u0077ord":"` + Redacted + `"}`},
		{"json dotted name", "application/json", `{"user.password":"SECRET"}`, `{"user.password":"` + Redacted + `"}`},
		{"json url", "application/json", `{"next":"/cb?code=SECRET"}`, `{"next":"` + Redacted + `"}`},
		{"json flags", "application/json", `{"password":null,"token":true}`, `{"password":null,"token":true}`},
		{"json cut after the name", "application/json", `{"password":`, `{"password":`},
		{"xml", "text/xml", `<u id="1"><wsse:Password Type="t">SECRET</wsse:Password></u>`, `<u id="1"><wsse:Password Type="t">` + Redacted + `</wsse:Password></u>`},
		{"xml cdata", "application/soap+xml", `<password><![CDATA[SECRET]]></password>`, `<password>` + Redacted + `</password>`},
		{"xml attribute", "text/xml", `<login user="ann" password="SECRET"/>`, `<login user="ann" password="` + Redacted + `"/>`},
		{
			"multipart", multipart,
			"--x\r\nContent-Disposition: form-data; name=\"user\"\r\n\r\nann\r\n--x\r\nContent-Disposition: form-data; name=\"password\"\r\n\r\nSECRET\r\n--x--",
			"--x\r\nContent-Disposition: form-data; name=\"user\"\r\n\r\nann\r\n--x\r\nContent-Disposition: form-data; name=\"password\"\r\n\r\n" + Redacted + "\r\n--x--",
		},
		{
			"multipart cut off", multipart,
			"--x\r\nContent-Disposition: form-data; name=\"password\"\r\nContent-Type: text/plain\r\n\r\nSECR",
			"--x\r\nContent-Disposition: form-data; name=\"password\"\r\nContent-Type: text/plain\r\n\r\n" + Redacted,
		},
		{"json in json", "application/json", `{"data":"{\"password\":\"SECRET\"}"}`, `{"data":"` + Redacted + `"}`},
		{"json in json cut off", "application/json", `{"data":"{\"password\":\"SECR`, `{"data":"` + Redacted + `"`},
		{"json escaped url", "application/json", `{"next":"/cb?a=1\u0026code=SECRET"}`, `{"next":"` + Redacted + `"}`},
		{"json escaped slashes", "application/json", `{"db":"mysql:\/\/root:SECRET@db\/app"}`, `{"db":"` + Redacted + `"}`},
		{"json behind a number", "text/plain", `42["login",{"password":"SECRET"}]`, `42["login",{"password":"` + Redacted + `"}]`},
		{"json as multipart", multipart, `{"password":"SECRET"}`, `{"password":"` + Redacted + `"}`},
		{"xml in cdata", "text/xml", `<arg0><![CDATA[<password>SECRET</password>]]></arg0>`, `<arg0><![CDATA[<password>` + Redacted + `</password>]]></arg0>`},
		{"xml children", "text/xml", `<password><value>SECRET</value></password><b>1</b>`, `<password>` + Redacted + `</password><b>1</b>`},
		{"xml name prefix", "text/xml", `<token><tokenId>1</tokenId><value>SECRET</value></token>`, `<token>` + Redacted + `</token>`},
		{"xml-rpc", "text/xml", `<methodCall><params><param><value>SECRET</value></param></params></methodCall>`, `<methodCall><params><param><value>` + Redacted + `</value></param></params></methodCall>`},
		{"form cut in an escape", form, `next=%2Fcb%3Ftoken%3DSECRET%2`, `next=` + Redacted},
		{"form nested name", form, `user[pass]=SECRET&country_code=DE`, `user[pass]=` + Redacted + `&country_code=DE`},
		{"plain text", "text/plain", "hello, world", "hello, world"},
	} {
		if got := redactBody(c.body, c.contentType); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.name, got, c.want)
		}
	}
}

// Attackers choose every byte, so the cost must not grow with the depth.
func TestRedactDeepJSONInLinearTime(t *testing.T) {
	depth := 200_000
	start := time.Now()
	redactBody(strings.Repeat(`{"a":`, depth), "application/json")
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("took %v", took)
	}
}

func TestSecondsIgnoresWhatNginxNeverWrites(t *testing.T) {
	for in, want := range map[string]float64{
		"0.010, 0.020": 0.03, "-": 0, "NaN": 0, "Inf": 0, "-Inf": 0, "-1": 0, "1e300": 0, "NaN, 1.5": 1.5,
	} {
		if got := seconds(map[string]string{"rt": in}, "rt"); got < want-1e-9 || got > want+1e-9 {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
}
