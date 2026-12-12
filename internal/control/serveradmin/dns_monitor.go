package serveradmin

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"net"
	"strings"
	"sync"
	"time"

	"github.com/nakroteck/nakpanel/internal/site"
	"golang.org/x/net/dns/dnsmessage"
)

type serialObservation struct {
	primary, secondary int64 // -1 indicates no authoritative response
	at                 time.Time
}

func (o serialObservation) describe(expected int64, now time.Time) (string, bool) {
	switch {
	case o.at.IsZero():
		return "Waiting for both nameservers to be checked.", false
	case now.Sub(o.at) > 10*time.Minute:
		return "Last nameserver check is out of date.", false
	case o.primary < 0 && o.secondary < 0:
		return "Neither nameserver returned an authoritative SOA.", false
	case o.primary < 0:
		return fmt.Sprintf("Primary unavailable. Secondary answered with serial %d.", o.secondary), false
	case o.secondary < 0:
		return fmt.Sprintf("Secondary unavailable. Primary answered with serial %d.", o.primary), false
	case o.primary != o.secondary:
		return fmt.Sprintf("Serial mismatch. Primary %d, secondary %d.", o.primary, o.secondary), false
	case expected >= 0 && o.primary != expected:
		return fmt.Sprintf("Both servers report serial %d. Expected %d.", o.primary, expected), false
	default:
		return fmt.Sprintf("Primary and secondary agree on serial %d.", o.primary), true
	}
}

// Only the operator supplies addresses. No DNS record or browser input controls
// where the monitor sends packets. Requests read cached observations only.
func StartDNSMonitor(ctx context.Context, db *sql.DB, primary, secondary string) func(string, int64) (string, bool) {
	p, s := net.ParseIP(strings.TrimSpace(primary)), net.ParseIP(strings.TrimSpace(secondary))
	if p == nil || s == nil || p.Equal(s) || !p.IsGlobalUnicast() || !s.IsGlobalUnicast() {
		return func(string, int64) (string, bool) {
			return "Replication monitoring is off. Ask the server administrator to configure both nameservers.", false
		}
	}
	peers := [2]string{net.JoinHostPort(p.String(), "53"), net.JoinHostPort(s.String(), "53")}
	var mu sync.RWMutex
	var snapshot map[string]serialObservation
	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for ctx.Err() == nil {
			cycle, cancel := context.WithTimeout(ctx, 4*time.Minute)
			results, detail, err := monitorZones(cycle, db, peers)
			cancel()
			if err != nil {
				detail = "Could not finish authoritative DNS checks."
				log.Printf("DNS monitor: %v", err)
			}
			mu.Lock()
			snapshot = results
			mu.Unlock()
			if err := SyncHealthAlert(ctx, db, "maintenance:dns-replication", "Authoritative DNS needs attention", detail); err != nil && ctx.Err() == nil {
				log.Printf("DNS monitor alert: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func(zone string, expected int64) (string, bool) {
		mu.RLock()
		o := snapshot[zone]
		mu.RUnlock()
		msg, healthy := o.describe(expected, time.Now())
		if !o.at.IsZero() {
			msg += " Checked " + o.at.UTC().Format("15:04 UTC") + "."
		}
		return msg, healthy
	}
}

func monitorZones(ctx context.Context, db *sql.DB, peers [2]string) (map[string]serialObservation, string, error) {
	rows, err := db.QueryContext(ctx, `SELECT domain, CASE WHEN mode='primary' THEN serial ELSE -1 END FROM dns_zones WHERE mode IN ('primary','secondary') AND status='active' ORDER BY domain`)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	type zone struct {
		name   string
		serial int64
		obs    serialObservation
	}
	var zones []zone
	for rows.Next() {
		var z zone
		if err := rows.Scan(&z.name, &z.serial); err != nil {
			return nil, "", err
		}
		zones = append(zones, z)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	tasks := make(chan *zone)
	var workers sync.WaitGroup
	for range min(12, len(zones)) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for z := range tasks {
				z.obs = probeZone(ctx, z.name, peers)
			}
		}()
	}
	for i := range zones {
		if ctx.Err() != nil {
			break
		}
		tasks <- &zones[i]
	}
	close(tasks)
	workers.Wait()
	if ctx.Err() != nil {
		return nil, "", ctx.Err()
	}
	result := make(map[string]serialObservation, len(zones))
	var problems []string
	failures := 0
	for _, z := range zones {
		result[z.name] = z.obs
		if msg, ok := z.obs.describe(z.serial, time.Now()); !ok {
			failures++
			if len(problems) < 5 {
				problems = append(problems, z.name+" — "+msg)
			}
		}
	}
	if failures > len(problems) {
		problems = append(problems, fmt.Sprintf("And %d more zones.", failures-len(problems)))
	}
	return result, strings.Join(problems, " "), nil
}

func probeZone(ctx context.Context, zone string, peers [2]string) serialObservation {
	read := func(addr string) int64 {
		serial, err := authoritativeSerial(ctx, addr, zone)
		if err != nil {
			return -1
		}
		return int64(serial)
	}
	return serialObservation{primary: read(peers[0]), secondary: read(peers[1]), at: time.Now()}
}

func authoritativeSerial(ctx context.Context, addr, zone string) (uint32, error) {
	if err := site.ValidateDomain(zone); err != nil {
		return 0, err
	}
	name, err := dnsmessage.NewName(zone + ".")
	if err != nil {
		return 0, err
	}
	var id [2]byte
	if _, err = rand.Read(id[:]); err != nil {
		return 0, err
	}
	q := dnsmessage.Question{Name: name, Type: dnsmessage.TypeSOA, Class: dnsmessage.ClassINET}
	query := dnsmessage.Message{Header: dnsmessage.Header{ID: binary.BigEndian.Uint16(id[:])}, Questions: []dnsmessage.Question{q}}
	data, err := query.Pack()
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	c, err := (&net.Dialer{}).DialContext(ctx, "udp", addr)
	if err != nil {
		return 0, err
	}
	defer c.Close()
	deadline, _ := ctx.Deadline()
	if err = c.SetDeadline(deadline); err != nil {
		return 0, err
	}
	if _, err = c.Write(data); err != nil {
		return 0, err
	}
	buf := make([]byte, 4096)
	n, err := c.Read(buf)
	if err != nil {
		return 0, err
	}
	var r dnsmessage.Message
	if err = r.Unpack(buf[:n]); err != nil {
		return 0, err
	}
	if r.ID != query.ID || r.OpCode != 0 || !r.Response || !r.Authoritative || r.Truncated || r.RCode != dnsmessage.RCodeSuccess || len(r.Questions) != 1 || r.Questions[0] != q {
		return 0, errors.New("invalid authoritative response")
	}
	for _, answer := range r.Answers {
		if soa, ok := answer.Body.(*dnsmessage.SOAResource); ok && answer.Header.Class == q.Class && strings.EqualFold(answer.Header.Name.String(), name.String()) {
			return soa.Serial, nil
		}
	}
	return 0, errors.New("zone SOA missing")
}
