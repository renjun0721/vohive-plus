// Package workflow adds opt-in workflows without changing the classic task scheduler.
package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Trigger struct {
	Kind            string `json:"kind"`
	IntervalSeconds int    `json:"interval_seconds,omitempty"`
	DeviceID        string `json:"device_id,omitempty"`
	Contains        string `json:"contains,omitempty"`
}
type Step struct {
	Kind    string `json:"kind"`
	Text    string `json:"text,omitempty"`
	Seconds int    `json:"seconds,omitempty"`
	TaskID  uint64 `json:"task_id,omitempty"`
}
type Definition struct {
	Name    string  `json:"name"`
	Enabled bool    `json:"enabled"`
	Trigger Trigger `json:"trigger"`
	Steps   []Step  `json:"steps"`
}
type Flow struct {
	ID         uint64     `gorm:"primaryKey" json:"id"`
	Definition Definition `gorm:"serializer:json;type:text" json:"definition"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

func (Flow) TableName() string { return "personal_workflows" }

type StepResult struct {
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}
type Run struct {
	ID        uint64       `gorm:"primaryKey" json:"id"`
	FlowID    uint64       `gorm:"uniqueIndex:workflow_event" json:"flow_id"`
	EventKey  string       `gorm:"uniqueIndex:workflow_event" json:"event_key"`
	Status    string       `gorm:"index" json:"status"`
	Snapshot  Definition   `gorm:"serializer:json;type:text" json:"snapshot"`
	Event     Event        `gorm:"serializer:json;type:text" json:"event"`
	Results   []StepResult `gorm:"serializer:json;type:text" json:"results"`
	Error     string       `json:"error,omitempty"`
	CreatedAt time.Time    `json:"created_at"`
	UpdatedAt time.Time    `json:"updated_at"`
}

func (Run) TableName() string { return "personal_workflow_runs" }

type state struct {
	Key   string `gorm:"primaryKey"`
	Value uint64
}

func (state) TableName() string { return "personal_workflow_state" }

type Event struct {
	ID       uint64 `json:"id"`
	DeviceID string `json:"device_id,omitempty"`
	Sender   string `json:"sender,omitempty"`
	Content  string `json:"content,omitempty"`
}
type Hooks struct {
	Notify        func(context.Context, string) error
	Task          func(context.Context, uint64) error
	InitialCursor func(context.Context) (uint64, error)
	Messages      func(context.Context, uint64) ([]Event, error)
	OnError       func(error)
}
type Service struct {
	db     *gorm.DB
	hooks  Hooks
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	wake   chan struct{}
}

func Validate(d Definition) error {
	if strings.TrimSpace(d.Name) == "" || len(d.Name) > 160 {
		return errors.New("工作流名称不能为空且不能超过 160 字节")
	}
	switch d.Trigger.Kind {
	case "manual", "sms_received":
	case "interval":
		if d.Trigger.IntervalSeconds < 60 || d.Trigger.IntervalSeconds > 2592000 {
			return errors.New("定时间隔应为 60 秒到 30 天")
		}
	default:
		return errors.New("不支持的触发器")
	}
	if len(d.Trigger.Contains) > 500 {
		return errors.New("短信匹配文本过长")
	}
	if len(d.Steps) == 0 || len(d.Steps) > 20 {
		return errors.New("工作流需要 1 到 20 个步骤")
	}
	totalDelay := 0
	for _, s := range d.Steps {
		switch s.Kind {
		case "notify":
			if strings.TrimSpace(s.Text) == "" || len(s.Text) > 4000 {
				return errors.New("通知内容不能为空且不能超过 4000 字节")
			}
		case "delay":
			if s.Seconds < 1 || s.Seconds > 60 {
				return errors.New("单次等待应为 1 到 60 秒")
			}
			totalDelay += s.Seconds
		case "task":
			if s.TaskID == 0 {
				return errors.New("请选择已有定时任务")
			}
		default:
			return errors.New("不支持的工作流步骤")
		}
	}
	if totalDelay > 120 {
		return errors.New("累计等待不能超过 120 秒")
	}
	return nil
}
func Start(database *gorm.DB, h Hooks) (*Service, error) {
	if database == nil {
		return nil, errors.New("数据库不可用")
	}
	if err := database.AutoMigrate(&Flow{}, &Run{}, &state{}); err != nil {
		return nil, err
	}
	// Never replay an interrupted SMS/call after a crash: its external outcome is unknown.
	if err := database.Model(&Run{}).Where("status = ?", "running").Updates(map[string]any{"status": "interrupted", "error": "服务重启，执行结果可能不确定；不会自动重放"}).Error; err != nil {
		return nil, err
	}
	var cursor state
	err := database.First(&cursor, "key = ?", "sms_cursor").Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		var id uint64
		if h.InitialCursor != nil {
			id, err = h.InitialCursor(context.Background())
			if err != nil {
				return nil, err
			}
		}
		if err = database.Clauses(clause.OnConflict{DoNothing: true}).Create(&state{Key: "sms_cursor", Value: id}).Error; err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{db: database, hooks: h, ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1)}
	s.wg.Add(2)
	go s.poll()
	go s.worker()
	return s, nil
}
func (s *Service) Stop(ctx context.Context) error {
	s.cancel()
	done := make(chan struct{})
	go func() { s.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (s *Service) Save(ctx context.Context, id uint64, d Definition) (Flow, error) {
	if err := Validate(d); err != nil {
		return Flow{}, err
	}
	f := Flow{ID: id, Definition: d}
	if id == 0 {
		var count int64
		if err := s.db.WithContext(ctx).Model(&Flow{}).Count(&count).Error; err != nil {
			return f, err
		}
		if count >= 100 {
			return f, errors.New("最多保存 100 个工作流")
		}
		err := s.db.WithContext(ctx).Create(&f).Error
		return f, err
	}
	var old Flow
	if err := s.db.WithContext(ctx).First(&old, id).Error; err != nil {
		return f, err
	}
	old.Definition = d
	err := s.db.WithContext(ctx).Save(&old).Error
	return old, err
}
func (s *Service) List(ctx context.Context) ([]Flow, error) {
	f := []Flow{}
	err := s.db.WithContext(ctx).Order("id desc").Find(&f).Error
	return f, err
}
func (s *Service) Delete(ctx context.Context, id uint64) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r := tx.Delete(&Flow{}, id)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return tx.Model(&Run{}).Where("flow_id = ? AND status = ?", id, "queued").Updates(map[string]any{"status": "cancelled", "error": "工作流已删除"}).Error
	})
}
func (s *Service) Runs(ctx context.Context, id uint64) ([]Run, error) {
	r := []Run{}
	q := s.db.WithContext(ctx).Order("id desc").Limit(100)
	if id != 0 {
		q = q.Where("flow_id = ?", id)
	}
	err := q.Find(&r).Error
	return r, err
}
func (s *Service) Manual(ctx context.Context, id uint64) (Run, error) {
	var f Flow
	if err := s.db.WithContext(ctx).First(&f, id).Error; err != nil {
		return Run{}, err
	}
	return s.enqueue(ctx, f, "manual:"+strconv.FormatInt(time.Now().UnixNano(), 10), Event{})
}
func (s *Service) enqueue(ctx context.Context, f Flow, key string, e Event) (Run, error) {
	r := Run{FlowID: f.ID, EventKey: key, Status: "queued", Snapshot: f.Definition, Event: e, Results: []StepResult{}}
	result := s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&r)
	if result.Error != nil {
		return r, result.Error
	}
	if result.RowsAffected > 0 {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
	return r, nil
}
func (s *Service) report(err error) {
	if err != nil && s.hooks.OnError != nil {
		s.hooks.OnError(err)
	}
}
func (s *Service) poll() {
	defer s.wg.Done()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case now := <-ticker.C:
			s.report(s.tick(now))
		}
	}
}
func (s *Service) tick(now time.Time) error {
	flows, err := s.List(s.ctx)
	if err != nil {
		return err
	}
	for _, f := range flows {
		if !f.Definition.Enabled || f.Definition.Trigger.Kind != "interval" {
			continue
		}
		n := f.Definition.Trigger.IntervalSeconds
		if n < 60 {
			continue
		}
		bucket := now.Unix() / int64(n)
		if _, err = s.enqueue(s.ctx, f, fmt.Sprintf("interval:%d:%d", n, bucket), Event{}); err != nil {
			return err
		}
	}
	if s.hooks.Messages == nil {
		return nil
	}
	var c state
	if err = s.db.First(&c, "key = ?", "sms_cursor").Error; err != nil {
		return err
	}
	events, err := s.hooks.Messages(s.ctx, c.Value)
	if err != nil {
		return err
	}
	for _, e := range events {
		if e.ID <= c.Value {
			continue
		}
		for _, f := range flows {
			d := f.Definition
			if !d.Enabled || d.Trigger.Kind != "sms_received" {
				continue
			}
			if d.Trigger.DeviceID != "" && d.Trigger.DeviceID != e.DeviceID {
				continue
			}
			if d.Trigger.Contains != "" && !strings.Contains(e.Content, d.Trigger.Contains) {
				continue
			}
			if _, err = s.enqueue(s.ctx, f, fmt.Sprintf("sms:%d", e.ID), e); err != nil {
				return err
			}
		}
		if err = s.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&state{Key: fmt.Sprintf("sms_seen:%d", e.ID), Value: e.ID}).Error; err != nil {
			return err
		}
	}
	return nil
}
func (s *Service) worker() {
	defer s.wg.Done()
	timer := time.NewTicker(time.Second)
	defer timer.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.wake:
		case <-timer.C:
		}
		for {
			if s.ctx.Err() != nil {
				return
			}
			var r Run
			err := s.db.Where("status = ?", "queued").Order("id").First(&r).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				break
			}
			if err != nil {
				s.report(err)
				break
			}
			var current Flow
			if err = s.db.First(&current, r.FlowID).Error; err != nil || (!current.Definition.Enabled && !strings.HasPrefix(r.EventKey, "manual:")) {
				if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
					s.report(err)
					break
				}
				s.report(s.db.Model(&Run{}).Where("id = ? AND status = ?", r.ID, "queued").Updates(map[string]any{"status": "cancelled", "error": "工作流已停用或删除"}).Error)
				continue
			}
			claim := s.db.Model(&Run{}).Where("id = ? AND status = ?", r.ID, "queued").Update("status", "running")
			if claim.Error != nil {
				s.report(claim.Error)
				break
			}
			if claim.RowsAffected == 0 {
				continue
			}
			s.execute(&r)
		}
	}
}
func (s *Service) execute(r *Run) {
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Minute)
	defer cancel()
	r.Status = "running"
	for _, step := range r.Snapshot.Steps {
		result := StepResult{Kind: step.Kind, Status: "running"}
		r.Results = append(r.Results, result)
		if err := s.persist(r); err != nil {
			s.report(err)
			return
		}
		err := ctx.Err()
		if err == nil {
			switch step.Kind {
			case "notify":
				if s.hooks.Notify == nil {
					err = errors.New("通知服务不可用")
				} else {
					err = s.hooks.Notify(ctx, expand(step.Text, r.Event))
				}
			case "task":
				if s.hooks.Task == nil {
					err = errors.New("定时任务服务不可用")
				} else {
					err = s.hooks.Task(ctx, step.TaskID)
				}
			case "delay":
				t := time.NewTimer(time.Duration(step.Seconds) * time.Second)
				select {
				case <-ctx.Done():
					err = ctx.Err()
				case <-t.C:
				}
				t.Stop()
			default:
				err = errors.New("不支持的步骤")
			}
		}
		last := &r.Results[len(r.Results)-1]
		last.Status = "success"
		if err != nil {
			last.Status = "failed"
			last.Error = err.Error()
			r.Error = err.Error()
			r.Status = "failed"
			s.report(s.persist(r))
			return
		}
		if err = s.persist(r); err != nil {
			s.report(err)
			return
		}
	}
	r.Status = "success"
	s.report(s.persist(r))
}
func (s *Service) persist(r *Run) error {
	return s.db.Model(&Run{}).Where("id = ?", r.ID).Updates(map[string]any{"status": r.Status, "error": r.Error, "results": jsonText(r.Results), "updated_at": time.Now()}).Error
}
func jsonText(v any) string { b, _ := json.Marshal(v); return string(b) }
func expand(text string, e Event) string {
	return strings.NewReplacer("{{sms.content}}", e.Content, "{{sms.sender}}", e.Sender, "{{device.id}}", e.DeviceID).Replace(text)
}
