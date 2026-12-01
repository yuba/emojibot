package main

import (
	"database/sql"
	"encoding/json"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct{ db *sql.DB }

type Proposal struct {
	ID            int64
	RequestNoteID string
	RequesterID   string
	Requester     string
	Code          string
	Category      string
	Tags          []string
	License       string
	PollNoteID    string
	FileID        string
	ExpiresAt     time.Time
	LastRenoteAt  time.Time
	Status        string
}

func OpenStore(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
CREATE TABLE IF NOT EXISTS kv (k TEXT PRIMARY KEY, v TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS proposals (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  request_note_id TEXT NOT NULL UNIQUE,
  requester_id TEXT NOT NULL,
  requester TEXT NOT NULL,
  code TEXT NOT NULL,
  category TEXT NOT NULL,
  tags TEXT NOT NULL,
  license TEXT NOT NULL DEFAULT '',
  poll_note_id TEXT NOT NULL,
  file_id TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  last_renote_at INTEGER NOT NULL,
  status TEXT NOT NULL DEFAULT 'open',
  finished_at INTEGER
);
CREATE INDEX IF NOT EXISTS proposals_status ON proposals(status);`)
	if err != nil {
		return nil, err
	}
	return &Store{db}, nil
}

func (s *Store) Get(k string) string {
	var v string
	_ = s.db.QueryRow(`SELECT v FROM kv WHERE k=?`, k).Scan(&v)
	return v
}

func (s *Store) Set(k, v string) error {
	_, err := s.db.Exec(`INSERT INTO kv(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, k, v)
	return err
}

func (s *Store) AddProposal(p Proposal) error {
	tags, _ := json.Marshal(p.Tags)
	_, err := s.db.Exec(`INSERT INTO proposals
(request_note_id,requester_id,requester,code,category,tags,license,poll_note_id,file_id,expires_at,last_renote_at)
VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		p.RequestNoteID, p.RequesterID, p.Requester, p.Code, p.Category, string(tags), p.License,
		p.PollNoteID, p.FileID, p.ExpiresAt.UnixMilli(), p.LastRenoteAt.UnixMilli())
	return err
}

func (s *Store) OpenProposals() ([]Proposal, error) {
	rows, err := s.db.Query(`SELECT id,request_note_id,requester_id,requester,code,category,tags,license,
poll_note_id,file_id,expires_at,last_renote_at,status FROM proposals WHERE status='open' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Proposal
	for rows.Next() {
		var p Proposal
		var tags string
		var exp, last int64
		if err := rows.Scan(&p.ID, &p.RequestNoteID, &p.RequesterID, &p.Requester, &p.Code, &p.Category,
			&tags, &p.License, &p.PollNoteID, &p.FileID, &exp, &last, &p.Status); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(tags), &p.Tags)
		p.ExpiresAt, p.LastRenoteAt = time.UnixMilli(exp), time.UnixMilli(last)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) HasOpenCode(code string) bool {
	var n int
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM proposals WHERE status='open' AND lower(code)=lower(?)`, code).Scan(&n)
	return n > 0
}

func (s *Store) Finish(id int64, status string) error {
	_, err := s.db.Exec(`UPDATE proposals SET status=?, finished_at=? WHERE id=?`, status, time.Now().UnixMilli(), id)
	return err
}

func (s *Store) TouchRenote(id int64, t time.Time) error {
	_, err := s.db.Exec(`UPDATE proposals SET last_renote_at=? WHERE id=?`, t.UnixMilli(), id)
	return err
}
