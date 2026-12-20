package lab

import (
	"bytes"
	"crypto/md5"
	"embed"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed web/*
var webFiles embed.FS

type Server struct {
	store  *Store
	static http.Handler
}

func NewServer(store *Store) http.Handler {
	sub, err := fs.Sub(webFiles, "web")
	if err != nil {
		panic(err)
	}
	return &Server{store: store, static: http.FileServer(http.FS(sub))}
}

func writeJSON(w http.ResponseWriter, status int, out any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(out); err != nil {
		log.Printf("JSON response: %v", err)
	}
}

func apiError(err error) *APIError {
	var e *APIError
	if errors.As(err, &e) {
		return e
	}
	log.Printf("internal error: %v", err)
	return &APIError{"InternalFailure", "Internal error; check the server log", 500}
}

func (s *Server) run(service, action string, p Params, base string) (any, error) {
	return s.store.transaction(func(st *State) (any, error) {
		return executeObserved(st, service, action, p, base)
	})
}

func decodeJSON(r *http.Request, dest any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(dest); err != nil {
		return invalid("Invalid JSON: " + err.Error())
	}
	if d.Decode(new(any)) != io.EOF {
		return invalid("Exactly one JSON document is required")
	}
	return nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; script-src 'self'; connect-src 'self'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	requestID := id("req-")
	w.Header().Set("x-amzn-RequestId", requestID)
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	if host != "localhost" && !net.ParseIP(host).IsLoopback() {
		writeJSON(w, 403, &APIError{"AccessDenied", "Only loopback hosts are accepted", 403})
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Host != r.Host || u.Scheme != "http" {
			writeJSON(w, 403, &APIError{"AccessDenied", "Origin not allowed", 403})
			return
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, 5<<20)
	base := "http://" + r.Host
	switch {
	case r.URL.Path == "/healthz":
		writeJSON(w, 200, map[string]string{"status": "ok", "mode": "local-simulation"})
	case strings.HasPrefix(r.URL.Path, "/api/"):
		s.api(w, r, base)
	case r.URL.Path == "/console" || strings.HasPrefix(r.URL.Path, "/console/"):
		if r.Method != "GET" && r.Method != "HEAD" {
			w.WriteHeader(405)
			return
		}
		clone := r.Clone(r.Context())
		u := *r.URL
		clone.URL = &u
		clone.URL.Path = strings.TrimPrefix(r.URL.Path, "/console")
		if clone.URL.Path == "" {
			http.Redirect(w, r, "/console/", http.StatusTemporaryRedirect)
			return
		}
		s.static.ServeHTTP(w, clone)
	case r.Header.Get("X-Amz-Target") != "":
		s.jsonProtocol(w, r, base)
	case r.Method == "POST" && strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded"):
		s.snsProtocol(w, r)
	case r.URL.Path == "/" && r.Method == "GET" && strings.Contains(r.Header.Get("Accept"), "text/html"):
		http.Redirect(w, r, "/console/", http.StatusTemporaryRedirect)
	default:
		s.s3Protocol(w, r)
	}
}

func (s *Server) api(w http.ResponseWriter, r *http.Request, base string) {
	var out any
	var err error
	switch {
	case r.URL.Path == "/api/state" && r.Method == "GET":
		out, err = s.store.Snapshot()
	case r.URL.Path == "/api/labs" && r.Method == "GET":
		out = labs
	case (r.URL.Path == "/api/labs/start" || r.URL.Path == "/api/labs/verify") && r.Method == "POST":
		var input struct{ ID string }
		err = decodeJSON(r, &input)
		if err == nil {
			out, err = s.store.transaction(func(st *State) (any, error) {
				if r.URL.Path == "/api/labs/start" {
					return startGuidedLab(st, input.ID, base)
				}
				return verifyGuidedLab(st, input.ID, base)
			})
		}
	case r.URL.Path == "/api/labs/deploy" && r.Method == "POST":
		var input struct{ ID string }
		err = decodeJSON(r, &input)
		if err == nil {
			out, err = s.store.transaction(func(st *State) (any, error) { return deployLab(st, input.ID, base) })
		}
	case r.URL.Path == "/api/labs/check" && r.Method == "POST":
		var input struct{ ID string }
		err = decodeJSON(r, &input)
		if err == nil {
			out, err = s.store.transaction(func(st *State) (any, error) { return checkLab(st, input.ID) })
		}
	case r.URL.Path == "/api/execute" && r.Method == "POST":
		var input struct {
			Service string `json:"service"`
			Action  string `json:"action"`
			Params  Params `json:"params"`
		}
		err = decodeJSON(r, &input)
		if err == nil {
			out, err = s.run(input.Service, input.Action, input.Params, base)
			if o, ok := out.(Object); ok {
				out = map[string]any{"Body": string(o.Data), "ETag": o.ETag, "ContentType": o.ContentType, "Size": len(o.Data)}
			}
		}
	default:
		err = &APIError{"NotFound", "Route or method not available", 404}
	}
	if err != nil {
		e := apiError(err)
		writeJSON(w, e.Status, e)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) jsonProtocol(w http.ResponseWriter, r *http.Request, base string) {
	target := r.Header.Get("X-Amz-Target")
	parts := strings.SplitN(target, ".", 2)
	var out any
	var err error
	service := ""
	if len(parts) == 2 {
		service = map[string]string{"AmazonSQS": "sqs", "DynamoDB_20120810": "dynamodb"}[parts[0]]
	}
	if service == "" || r.Method != "POST" {
		err = unsupported(target + " / " + r.Method)
	} else {
		p := Params{}
		err = decodeJSON(r, &p)
		if err == nil {
			out, err = s.run(service, parts[1], p, base)
		}
	}
	w.Header().Set("Content-Type", "application/x-amz-json-1.0")
	if err != nil {
		e := apiError(err)
		status := e.Status
		if service == "dynamodb" && status == 404 {
			status = 400
		}
		w.Header().Set("x-amzn-ErrorType", e.Code)
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]string{"__type": e.Code, "message": e.Message})
		return
	}
	json.NewEncoder(w).Encode(out)
}

func writeXML(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	io.WriteString(w, xml.Header)
	if err := xml.NewEncoder(w).Encode(value); err != nil {
		log.Printf("XML response: %v", err)
	}
}

func xmlError(w http.ResponseWriter, err error) {
	e := apiError(err)
	writeXML(w, e.Status, struct {
		XMLName   xml.Name `xml:"Error"`
		Code      string
		Message   string
		RequestID string `xml:"RequestId"`
	}{Code: e.Code, Message: e.Message, RequestID: w.Header().Get("x-amzn-RequestId")})
}

func (s *Server) s3Protocol(w http.ResponseWriter, r *http.Request) {
	rawPath := strings.TrimPrefix(r.URL.Path, "/")
	parts := strings.SplitN(rawPath, "/", 2)
	bucket, key := parts[0], ""
	if len(parts) == 2 {
		key = parts[1]
	}
	p := Params{"Bucket": bucket, "Key": key}
	q := r.URL.Query()
	for k := range q {
		switch k {
		case "list-type", "prefix", "encoding-type":
		case "x-id":
		default:
			xmlError(w, unsupported("S3 query "+k))
			return
		}
		if encoding := q.Get("encoding-type"); encoding != "" && encoding != "url" {
			xmlError(w, unsupported("encoding-type="+encoding))
			return
		}
	}
	for _, header := range []string{"Range", "If-Match", "If-None-Match", "If-Modified-Since", "If-Unmodified-Since", "X-Amz-Acl", "X-Amz-Tagging", "X-Amz-Server-Side-Encryption", "X-Amz-Copy-Source"} {
		if r.Header.Get(header) != "" {
			xmlError(w, unsupported(header))
			return
		}
	}
	if r.Header.Get("Content-Encoding") != "" {
		xmlError(w, unsupported("Content-Encoding; set AWS_REQUEST_CHECKSUM_CALCULATION=when_required"))
		return
	}
	action := ""
	switch {
	case bucket == "" && r.Method == "GET":
		action = "ListBuckets"
	case key == "" && r.Method == "PUT":
		b, err := io.ReadAll(r.Body)
		if err != nil {
			xmlError(w, invalid("Could not read the body"))
			return
		}
		if len(bytes.TrimSpace(b)) != 0 {
			xmlError(w, unsupported("CreateBucket only supports no LocationConstraint (us-east-1)"))
			return
		}
		action = "CreateBucket"
	case key == "" && r.Method == "GET":
		if q.Get("list-type") != "2" {
			xmlError(w, unsupported("Only ListObjectsV2: list-type=2"))
			return
		}
		action = "ListObjectsV2"
		p["Prefix"] = q.Get("prefix")
	case key == "" && r.Method == "HEAD":
		action = "HeadBucket"
	case key == "" && r.Method == "DELETE":
		action = "DeleteBucket"
	case key != "" && r.Method == "PUT":
		action = "PutObject"
		data, err := io.ReadAll(r.Body)
		if err != nil {
			xmlError(w, invalid("Object too large or invalid body (maximum 5 MiB)"))
			return
		}
		if checksum := r.Header.Get("Content-MD5"); checksum != "" {
			sum := md5.Sum(data)
			if checksum != base64.StdEncoding.EncodeToString(sum[:]) {
				xmlError(w, &APIError{"BadDigest", "Content-MD5 mismatch", 400})
				return
			}
		}
		p["Data"], p["ContentType"] = data, r.Header.Get("Content-Type")
	case key != "" && r.Method == "GET":
		action = "GetObject"
	case key != "" && r.Method == "HEAD":
		action = "HeadObject"
	case key != "" && r.Method == "DELETE":
		action = "DeleteObject"
	default:
		xmlError(w, unsupported(r.Method+" "+r.URL.Path))
		return
	}
	out, err := s.run("s3", action, p, "http://"+r.Host)
	if err != nil {
		xmlError(w, err)
		return
	}
	w.Header().Set("x-amz-request-id", w.Header().Get("x-amzn-RequestId"))
	switch action {
	case "ListBuckets":
		type bucketEntry struct {
			Name         string
			CreationDate string
		}
		items := []bucketEntry{}
		for _, name := range out.(map[string]any)["Buckets"].([]string) {
			items = append(items, bucketEntry{name, "2026-01-01T00:00:00Z"})
		}
		writeXML(w, 200, struct {
			XMLName xml.Name      `xml:"ListAllMyBucketsResult"`
			NS      string        `xml:"xmlns,attr"`
			Buckets []bucketEntry `xml:"Buckets>Bucket"`
		}{NS: "http://s3.amazonaws.com/doc/2006-03-01/", Buckets: items})
	case "ListObjectsV2":
		m := out.(map[string]any)
		type contents struct {
			Key          string
			Size         int
			ETag         string
			LastModified time.Time
		}
		b, _ := json.Marshal(m["Contents"])
		items := []contents{}
		json.Unmarshal(b, &items)
		prefix := q.Get("prefix")
		encoding := q.Get("encoding-type")
		if encoding == "url" {
			prefix = url.PathEscape(prefix)
			for i := range items {
				items[i].Key = url.PathEscape(items[i].Key)
			}
		}
		writeXML(w, 200, struct {
			XMLName      xml.Name `xml:"ListBucketResult"`
			NS           string   `xml:"xmlns,attr"`
			Name         string
			Prefix       string
			EncodingType string `xml:",omitempty"`
			KeyCount     int
			IsTruncated  bool
			Contents     []contents `xml:"Contents"`
		}{NS: "http://s3.amazonaws.com/doc/2006-03-01/", Name: bucket, Prefix: prefix, EncodingType: encoding, KeyCount: len(items), Contents: items})
	case "GetObject", "HeadObject":
		o := out.(Object)
		w.Header().Set("Content-Type", o.ContentType)
		w.Header().Set("ETag", o.ETag)
		w.Header().Set("Last-Modified", o.Modified.Format(http.TimeFormat))
		w.Header().Set("Content-Length", strconv.Itoa(len(o.Data)))
		if action == "GetObject" {
			w.Write(o.Data)
		}
	case "PutObject":
		w.Header().Set("ETag", out.(map[string]any)["ETag"].(string))
		w.WriteHeader(200)
	case "CreateBucket":
		w.Header().Set("Location", "/"+bucket)
		w.WriteHeader(200)
	case "DeleteObject", "DeleteBucket":
		w.WriteHeader(204)
	default:
		w.WriteHeader(200)
	}
}

func (s *Server) snsProtocol(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		xmlError(w, invalid("Invalid form"))
		return
	}
	action := r.PostForm.Get("Action")
	p := Params{}
	for k, values := range r.PostForm {
		if k != "Action" && k != "Version" {
			p[k] = values[0]
		}
	}
	out, err := s.run("sns", action, p, "http://"+r.Host)
	if err != nil {
		e := apiError(err)
		writeXML(w, e.Status, struct {
			XMLName xml.Name `xml:"ErrorResponse"`
			NS      string   `xml:"xmlns,attr"`
			Error   struct{ Type, Code, Message string }
		}{NS: "http://sns.amazonaws.com/doc/2010-03-31/", Error: struct{ Type, Code, Message string }{"Sender", e.Code, e.Message}})
		return
	}
	w.Header().Set("Content-Type", "text/xml")
	io.WriteString(w, xml.Header)
	encoder := xml.NewEncoder(w)
	start := xml.StartElement{Name: xml.Name{Local: action + "Response"}, Attr: []xml.Attr{{Name: xml.Name{Local: "xmlns"}, Value: "http://sns.amazonaws.com/doc/2010-03-31/"}}}
	encoder.EncodeToken(start)
	result := xml.StartElement{Name: xml.Name{Local: action + "Result"}}
	encoder.EncodeToken(result)
	b, _ := json.Marshal(out)
	var values map[string]any
	json.Unmarshal(b, &values)
	if err := encodeQueryXML(encoder, values); err != nil {
		log.Printf("SNS response: %v", err)
	}
	encoder.EncodeToken(result.End())
	encoder.EncodeElement(struct {
		RequestID string `xml:"RequestId"`
	}{w.Header().Get("x-amzn-RequestId")}, xml.StartElement{Name: xml.Name{Local: "ResponseMetadata"}})
	encoder.EncodeToken(start.End())
	encoder.Flush()
}

func encodeQueryXML(enc *xml.Encoder, fields map[string]any) error {
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		start := xml.StartElement{Name: xml.Name{Local: key}}
		if err := enc.EncodeToken(start); err != nil {
			return err
		}
		switch v := fields[key].(type) {
		case []any:
			for _, raw := range v {
				member := xml.StartElement{Name: xml.Name{Local: "member"}}
				enc.EncodeToken(member)
				if err := encodeQueryXML(enc, raw.(map[string]any)); err != nil {
					return err
				}
				enc.EncodeToken(member.End())
			}
		default:
			if err := enc.EncodeToken(xml.CharData(fmt.Sprint(v))); err != nil {
				return err
			}
		}
		if err := enc.EncodeToken(start.End()); err != nil {
			return err
		}
	}
	return nil
}
