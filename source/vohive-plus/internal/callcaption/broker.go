package callcaption

import (
	"sync"
	"time"
)

type Row struct {
	ID          string    `json:"id"`
	MediaID     string    `json:"media_id"`
	Speaker     string    `json:"speaker"`
	Text        string    `json:"text"`
	Translation string    `json:"translation"`
	Final       bool      `json:"final"`
	Error       string    `json:"error,omitempty"`
	At          time.Time `json:"at"`
	Revision    uint64    `json:"revision"`
}
type StreamState struct {
	MediaID string `json:"media_id"`
	Speaker string `json:"speaker"`
	State   string `json:"state"`
	Error   string `json:"error,omitempty"`
}
type Snapshot struct {
	Rows     []Row         `json:"rows"`
	Streams  []StreamState `json:"streams"`
	Revision uint64        `json:"revision"`
}

// The bounded buffer lives only in memory. No speech or transcript logger.
type Broker struct {
	mu       sync.Mutex
	rows     []Row
	streams  map[string]StreamState
	revision uint64
	epoch    uint64
	expiry   *time.Timer
}

func NewBroker() *Broker        { return &Broker{streams: map[string]StreamState{}} }
func (b *Broker) Epoch() uint64 { b.mu.Lock(); defer b.mu.Unlock(); return b.epoch }
func (b *Broker) Clear() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.expiry != nil {
		b.expiry.Stop()
		b.expiry = nil
	}
	b.rows = nil
	b.epoch++
	b.revision++
}
func (b *Broker) Publish(row Row, epoch uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if epoch != b.epoch {
		return
	}
	b.revision++
	row.Revision = b.revision
	for i := range b.rows {
		old := b.rows[i]
		if old.ID == row.ID {
			if row.At.IsZero() {
				row.At = old.At
			}
			b.rows[i] = row
			return
		}
	}
	if row.At.IsZero() {
		row.At = time.Now()
	}
	if len(b.rows) == 0 {
		b.expiry = time.AfterFunc(time.Hour, b.Clear)
	}
	b.rows = append(b.rows, row)
	if len(b.rows) > 200 {
		b.rows = b.rows[len(b.rows)-200:]
	}
}
func (b *Broker) State(s StreamState) {
	b.mu.Lock()
	defer b.mu.Unlock()
	k := s.MediaID + ":" + s.Speaker
	if s.State == "closed" {
		delete(b.streams, k)
	} else {
		b.streams[k] = s
	}
	b.revision++
}

// A slow translation must never replace newer ASR text or resurrect cleared rows.
func (b *Broker) Translate(id, original, translated, problem string, epoch uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if epoch != b.epoch {
		return
	}
	for i := range b.rows {
		if b.rows[i].ID == id && b.rows[i].Text == original {
			b.revision++
			b.rows[i].Translation = translated
			b.rows[i].Error = problem
			b.rows[i].Revision = b.revision
			return
		}
	}
}
func (b *Broker) Snapshot() Snapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	cutoff := time.Now().Add(-time.Hour)
	for len(b.rows) > 0 && b.rows[0].At.Before(cutoff) {
		b.rows = b.rows[1:]
		b.revision++
	}
	out := Snapshot{Rows: append([]Row{}, b.rows...), Streams: []StreamState{}, Revision: b.revision}
	for _, s := range b.streams {
		out.Streams = append(out.Streams, s)
	}
	return out
}
