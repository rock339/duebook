// Package scheduler expands and delivers reminders, and refreshes FX rates.
package scheduler

import (
	"context"
	"log"
	"strconv"
	"strings"
	"time"

	"duebook/internal/domain"
	"duebook/internal/fx"
	"duebook/internal/mailer"
	"duebook/internal/store"
)

// Result summarises one reminder pass.
type Result struct {
	Expanded int `json:"expanded"`
	Sent     int `json:"sent"`
	Failed   int `json:"failed"`
	Skipped  int `json:"skipped"`
}

// Scheduler owns the background loops.
type Scheduler struct {
	st       *store.Store
	fx       *fx.Refresher
	mailer   mailer.Sender
	emailTo  string
	logger   *log.Logger
	remindIn time.Duration
	fxEvery  time.Duration
}

// New builds a scheduler. Email is optional: pass a nil sender to disable it.
func New(st *store.Store, refresher *fx.Refresher, sender mailer.Sender, emailTo string,
	logger *log.Logger, remindEvery, fxEvery time.Duration) *Scheduler {
	if remindEvery <= 0 {
		remindEvery = 30 * time.Second
	}
	if fxEvery <= 0 {
		fxEvery = 6 * time.Hour
	}
	if logger == nil {
		logger = log.Default()
	}
	return &Scheduler{
		st: st, fx: refresher, mailer: sender, emailTo: emailTo,
		logger: logger, remindIn: remindEvery, fxEvery: fxEvery,
	}
}

// Run starts both loops and blocks until ctx is cancelled.
func (s *Scheduler) Run(ctx context.Context) {
	if res, err := s.RunOnce(ctx, time.Now()); err != nil {
		s.logger.Printf("scheduler: initial reminder pass: %v", err)
	} else {
		s.logger.Printf("scheduler: initial reminders expanded=%d sent=%d failed=%d", res.Expanded, res.Sent, res.Failed)
	}
	if s.fx != nil {
		if res, err := s.fx.Refresh(ctx, false); err != nil {
			s.logger.Printf("scheduler: initial fx refresh: %v", err)
		} else {
			s.logger.Printf("scheduler: fx %s %s rates=%d cached=%v", res.Base, res.Date, res.Count, res.Cached)
		}
	}

	remindTicker := time.NewTicker(s.remindIn)
	defer remindTicker.Stop()
	fxTicker := time.NewTicker(s.fxEvery)
	defer fxTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-remindTicker.C:
			if _, err := s.RunOnce(ctx, time.Now()); err != nil {
				s.logger.Printf("scheduler: reminders: %v", err)
			}
		case <-fxTicker.C:
			if s.fx == nil {
				continue
			}
			if res, err := s.fx.Refresh(ctx, false); err != nil {
				s.logger.Printf("scheduler: fx refresh failed, keeping old rates: %v", err)
			} else {
				s.logger.Printf("scheduler: fx %s %s rates=%d cached=%v", res.Base, res.Date, res.Count, res.Cached)
			}
		}
	}
}

// staleReminderWindow bounds how long a job may sit pending past its scheduled
// delivery time before the TTL backstop retires it as skipped.
const staleReminderWindow = 14 * 24 * time.Hour

// maxReminderAttempts mirrors the store's retry cap for a single reminder job.
const maxReminderAttempts = 3

// RunOnce expands reminders and delivers everything that is due.
func (s *Scheduler) RunOnce(ctx context.Context, now time.Time) (Result, error) {
	var res Result
	// TTL backstop: retire stuck pending jobs before expanding/delivering so the
	// due-cursor cannot re-process the same overdue job forever.
	stale, err := s.st.SkipStaleReminderJobs(ctx, now, staleReminderWindow, maxReminderAttempts)
	if err != nil {
		return res, err
	}
	res.Skipped += stale

	// Opportunistically prune expired/used password-reset tokens.
	if _, err := s.st.PurgeExpiredPasswordResets(ctx, now); err != nil {
		s.logger.Printf("scheduler: purge password resets: %v", err)
	}

	extra := []string{}
	if s.mailer != nil {
		extra = append(extra, "email")
	}
	expanded, err := s.st.ExpandReminders(ctx, now, extra)
	if err != nil {
		return res, err
	}
	res.Expanded = expanded

	for batch := 0; batch < 10; batch++ {
		jobs, err := s.st.DueReminderJobs(ctx, now, 50)
		if err != nil {
			return res, err
		}
		if len(jobs) == 0 {
			break
		}
		selected, superseded := collapseJobs(jobs)
		for _, job := range superseded {
			if err := s.st.MarkReminderSkipped(ctx, job.ID, "superseded by a closer reminder"); err != nil {
				res.Failed++
				continue
			}
			res.Skipped++
		}
		for _, job := range selected {
			switch job.Channel {
			case "inapp":
				if err := s.st.MarkReminderSent(ctx, job.ID); err != nil {
					res.Failed++
					continue
				}
				res.Sent++
			case "email":
				recipient := job.Recipient
				if recipient == "" {
					recipient = s.emailTo
				}
				if s.mailer == nil || recipient == "" {
					if err := s.st.MarkReminderSkipped(ctx, job.ID, "email channel disabled"); err != nil {
						res.Failed++
						continue
					}
					res.Skipped++
					continue
				}
				if err := s.mailer.Send(ctx, recipient, job.Title, job.Body); err != nil {
					s.logger.Printf("scheduler: email %s: %v", job.ID, err)
					if merr := s.st.MarkReminderFailed(ctx, job.ID, err.Error()); merr != nil {
						s.logger.Printf("scheduler: mark failed %s: %v", job.ID, merr)
					}
					res.Failed++
					continue
				}
				if err := s.st.MarkReminderSent(ctx, job.ID); err != nil {
					res.Failed++
					continue
				}
				res.Sent++
			}
		}
	}
	return res, nil
}

// collapseJobs keeps only the closest offset per subscription/date/channel when
// several catch-up reminders become due at the same time.
func collapseJobs(jobs []domain.ReminderJob) ([]domain.ReminderJob, []domain.ReminderJob) {
	type choice struct {
		job    domain.ReminderJob
		offset int
	}
	best := make(map[string]choice, len(jobs))
	superseded := make([]domain.ReminderJob, 0, len(jobs))
	for _, job := range jobs {
		parts := strings.Split(job.DedupeKey, ":")
		if len(parts) != 5 {
			key := job.DedupeKey
			best[key] = choice{job: job}
			continue
		}
		offset, err := strconv.Atoi(parts[3])
		if err != nil {
			key := job.DedupeKey
			best[key] = choice{job: job}
			continue
		}
		key := parts[0] + ":" + parts[1] + ":" + parts[2] + ":" + job.Channel
		current, ok := best[key]
		if !ok {
			best[key] = choice{job: job, offset: offset}
			continue
		}
		if offset < current.offset {
			superseded = append(superseded, current.job)
			best[key] = choice{job: job, offset: offset}
			continue
		}
		superseded = append(superseded, job)
	}
	selected := make([]domain.ReminderJob, 0, len(best))
	for _, c := range best {
		selected = append(selected, c.job)
	}
	return selected, superseded
}
