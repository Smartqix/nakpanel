package integrations

import (
	"bytes"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"github.com/nakroteck/nakpanel/internal/version"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	integrationState = "/var/lib/nakpanel/integrations"
	channelDir       = "/etc/nakpanel/release-channels"
)

var (
	errChannel            = errors.New("release channel verification failed")
	hostIDPattern         = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
	releaseVersionPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,6})(\.(0|[1-9][0-9]{0,6})){2}$`)
	commitPattern         = regexp.MustCompile(`^[a-f0-9]{40}$`)
	digestPattern         = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

func SetIntegrationPreference(action string) error {
	return setIntegrationPreference(integrationState, action)
}

func setIntegrationPreference(dir, action string) error {
	var name, value string
	switch action {
	case "publisher-pause":
		name, value = "publisher", "paused"
	case "publisher-resume":
		name, value = "publisher", "active"
	case "stable", "candidate", "off":
		name, value = "channel", action
	default:
		return errors.New("invalid integration preference")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".setting-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, err = f.WriteString(value); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}
func preference(dir, name, defaultValue string) string {
	path := filepath.Join(dir, name)
	st, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return defaultValue
	}
	if err != nil || !st.Mode().IsRegular() || st.Size() > 16 {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

type ReleaseReview struct {
	Channel, State, Installed, Architecture, Version, Commit, Digest string
	Sequence                                                         int64
	Rollout                                                          int
	Expires                                                          time.Time
}

func ReviewRelease() ReleaseReview {
	return reviewRelease(channelDir, preference(integrationState, "channel", "off"), version.Number(), runtime.GOARCH, time.Now())
}

func reviewRelease(dir, name, installed, arch string, now time.Time) ReleaseReview {
	out := ReleaseReview{Channel: name, Installed: installed, Architecture: arch, State: "unavailable"}
	if name == "off" {
		out.State = "off"
		return out
	}
	if name != "candidate" && name != "stable" {
		out.Channel = ""
		return out
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return out
	}
	defer root.Close()
	read := func(file string, limit int64) []byte {
		b, err := readPublisherFile(root, file, limit)
		if err != nil {
			return nil
		}
		return b
	}
	id := strings.TrimSpace(string(read("host-id", 150)))
	minimum, e := strconv.ParseInt(strings.TrimSpace(string(read(name+".minimum", 32))), 10, 64)
	if !hostIDPattern.MatchString(id) || e != nil || minimum < 1 {
		return out
	}
	key, rest := pem.Decode(read("channel.pem", 4096))
	if key == nil || key.Type != "PUBLIC KEY" || len(bytes.TrimSpace(rest)) > 0 {
		return out
	}
	pub, err := x509.ParsePKIXPublicKey(key.Bytes)
	rsaKey, ok := pub.(*rsa.PublicKey)
	if err != nil || !ok || rsaKey.N.BitLen() < 2048 {
		return out
	}
	data := read(name+".json", 16384)
	sig := read(name+".json.sig", 4096)
	sum := sha256.Sum256(data)
	if len(data) == 0 || rsa.VerifyPKCS1v15(rsaKey, crypto.SHA256, sum[:], sig) != nil {
		return out
	}
	checked, err := inspectRelease(data, out, id, minimum, now)
	if err != nil {
		return out
	}
	return checked
}

// Reject duplicate keys and case aliases, matching the channel staging CLI.
func channelObject(data []byte) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	d, err := dec.Token()
	if err != nil || d != json.Delim('{') {
		return nil, errChannel
	}
	result := map[string]json.RawMessage{}
	for dec.More() {
		token, err := dec.Token()
		key, ok := token.(string)
		var value json.RawMessage
		if err != nil || !ok || result[key] != nil || dec.Decode(&value) != nil || string(value) == "null" {
			return nil, errChannel
		}
		result[key] = value
	}
	if token, err := dec.Token(); err != nil || token != json.Delim('}') || dec.Decode(new(any)) != io.EOF {
		return nil, errChannel
	}
	return result, nil
}
func inspectRelease(data []byte, out ReleaseReview, host string, minimum int64, now time.Time) (ReleaseReview, error) {
	fields, err := channelObject(data)
	if err != nil || len(fields) != 8 {
		return out, errChannel
	}
	var schema, channel, expires string
	for key, dest := range map[string]any{"schema": &schema, "channel": &channel, "sequence": &out.Sequence, "rollout": &out.Rollout, "version": &out.Version, "expires": &expires, "commit": &out.Commit} {
		if json.Unmarshal(fields[key], dest) != nil {
			return out, errChannel
		}
	}
	if schema != "nakpanel.channel.v1" || channel != out.Channel || out.Sequence < minimum || out.Rollout < 0 || out.Rollout > 100 || !commitPattern.MatchString(out.Commit) || !releaseVersionPattern.MatchString(out.Version) || !releaseVersionPattern.MatchString(out.Installed) {
		return out, errChannel
	}
	const layout = "2006-01-02T15:04:05Z"
	out.Expires, err = time.Parse(layout, expires)
	if err != nil || out.Expires.Format(layout) != expires || !out.Expires.After(now) || out.Expires.After(now.Add(30*24*time.Hour)) {
		return out, errChannel
	}
	archives, err := channelObject(fields["archives"])
	if err != nil || archives[out.Architecture] == nil {
		return out, errChannel
	}
	for arch, val := range archives {
		var digest string
		if (arch != "amd64" && arch != "arm64") || json.Unmarshal(val, &digest) != nil || !digestPattern.MatchString(digest) {
			return out, errChannel
		}
		if arch == out.Architecture {
			out.Digest = digest
		}
	}
	if out.Version == out.Installed {
		out.State = "current"
		return out, nil
	}
	// Compare each component numerically without packing into a bounded integer.
	parts, installed := strings.Split(out.Version, "."), strings.Split(out.Installed, ".")
	for i, part := range parts {
		a, _ := strconv.Atoi(part)
		b, _ := strconv.Atoi(installed[i])
		if a < b {
			return out, errChannel
		}
		if a > b {
			break
		}
	}
	sum := sha256.Sum256([]byte(channel + "/" + host))
	out.State = "held"
	if int(binary.BigEndian.Uint64(sum[:8])%100) < out.Rollout {
		out.State = "eligible"
	}
	return out, nil
}
