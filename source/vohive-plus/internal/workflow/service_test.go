package workflow

import (
	"context"
	"errors"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"path/filepath"
	"testing"
	"time"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	d, e := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "workflow.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		t.Fatal(e)
	}
	if e = d.AutoMigrate(&Flow{}, &Run{}, &state{}); e != nil {
		t.Fatal(e)
	}
	sqlDB, _ := d.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	return d
}
func idle(t *testing.T, h Hooks) *Service {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := &Service{db: testDB(t), hooks: h, ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1)}
	if e := s.db.Create(&state{Key: "sms_cursor", Value: 10}).Error; e != nil {
		t.Fatal(e)
	}
	return s
}
func definition() Definition {
	return Definition{Name: "短信提醒", Enabled: true, Trigger: Trigger{Kind: "sms_received"}, Steps: []Step{{Kind: "notify", Text: "{{sms.sender}}：{{sms.content}}"}}}
}
func TestWorkflowValidation(t *testing.T) {
	d := definition()
	if e := Validate(d); e != nil {
		t.Fatal(e)
	}
	d.Steps = []Step{{Kind: "task"}}
	if Validate(d) == nil {
		t.Fatal("zero task accepted")
	}
	d.Steps = []Step{{Kind: "delay", Seconds: 61}}
	if Validate(d) == nil {
		t.Fatal("unbounded delay accepted")
	}
	d = definition()
	d.Trigger = Trigger{Kind: "interval", IntervalSeconds: 1}
	if Validate(d) == nil {
		t.Fatal("unbounded schedule accepted")
	}
}
func TestWorkflowSequentialFailureStopsFollowingSteps(t *testing.T) {
	calls := []string{}
	s := idle(t, Hooks{Notify: func(_ context.Context, text string) error { calls = append(calls, text); return nil }, Task: func(_ context.Context, id uint64) error {
		calls = append(calls, "task")
		return errors.New("任务失败")
	}})
	d := definition()
	d.Steps = append(d.Steps, Step{Kind: "task", TaskID: 7}, Step{Kind: "notify", Text: "不能执行"})
	f, e := s.Save(context.Background(), 0, d)
	if e != nil || f.ID == 0 {
		t.Fatalf("save: %+v %v", f, e)
	}
	r, e := s.enqueue(context.Background(), f, "sms:11", Event{ID: 11, Sender: "sender", Content: "正文"})
	if e != nil {
		t.Fatal(e)
	}
	s.execute(&r)
	if r.Status != "failed" || len(calls) != 2 || calls[0] != "sender：正文" || len(r.Results) != 2 {
		t.Fatalf("calls=%v run=%+v", calls, r)
	}
	var stored Run
	if e = s.db.First(&stored, r.ID).Error; e != nil || stored.Status != "failed" || len(stored.Results) != 2 {
		t.Fatalf("durable results=%+v %v", stored, e)
	}
}
func TestWorkflowEventDeduplicationAndLateMessage(t *testing.T) {
	batch := []Event{{ID: 12, Content: "hello"}}
	s := idle(t, Hooks{Messages: func(_ context.Context, c uint64) ([]Event, error) {
		if c != 10 {
			t.Errorf("watermark advanced past an incomplete SMS: %d", c)
		}
		return batch, nil
	}})
	if _, e := s.Save(context.Background(), 0, definition()); e != nil {
		t.Fatal(e)
	}
	now := time.Now()
	if e := s.tick(now); e != nil {
		t.Fatal(e)
	}
	if e := s.tick(now); e != nil {
		t.Fatal(e)
	}
	batch = []Event{{ID: 11, Content: "late assembled message"}}
	if e := s.tick(now); e != nil {
		t.Fatal(e)
	}
	var count int64
	s.db.Model(&Run{}).Count(&count)
	if count != 2 {
		t.Fatalf("duplicate or skipped event, runs=%d", count)
	}
	var seen int64
	s.db.Model(&state{}).Where("key LIKE ?", "sms_seen:%").Count(&seen)
	if seen != 2 {
		t.Fatalf("seen=%d", seen)
	}
}
func TestWorkflowDisabledAndFilteredDoNotTrigger(t *testing.T) {
	s := idle(t, Hooks{Messages: func(context.Context, uint64) ([]Event, error) {
		return []Event{{ID: 11, DeviceID: "other", Content: "hello"}}, nil
	}})
	d := definition()
	d.Trigger.DeviceID = "target"
	s.Save(context.Background(), 0, d)
	d.Enabled = false
	d.Trigger.DeviceID = ""
	s.Save(context.Background(), 0, d)
	if e := s.tick(time.Now()); e != nil {
		t.Fatal(e)
	}
	var n int64
	s.db.Model(&Run{}).Count(&n)
	if n != 0 {
		t.Fatal("disabled or wrong device triggered")
	}
}
func TestWorkflowRestartDoesNotReplayUnknownOutcome(t *testing.T) {
	d := testDB(t)
	f := Flow{Definition: definition()}
	d.Create(&f)
	r := Run{FlowID: f.ID, EventKey: "sms:11", Status: "running", Snapshot: f.Definition}
	d.Create(&r)
	calls := 0
	s, e := Start(d, Hooks{Notify: func(context.Context, string) error { calls++; return nil }, InitialCursor: func(context.Context) (uint64, error) { return 99, nil }})
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if e = s.Stop(ctx); e != nil {
		t.Fatal(e)
	}
	d.First(&r, r.ID)
	if r.Status != "interrupted" || calls != 0 {
		t.Fatalf("replayed uncertain run: status=%s calls=%d", r.Status, calls)
	}
	var c state
	d.First(&c, "key = ?", "sms_cursor")
	if c.Value != 99 {
		t.Fatal("historical SMS would be replayed")
	}
}
func TestWorkflowCancellationStopsWaiting(t *testing.T) {
	s := idle(t, Hooks{})
	d := definition()
	d.Steps = []Step{{Kind: "delay", Seconds: 60}}
	f, _ := s.Save(context.Background(), 0, d)
	r, _ := s.enqueue(context.Background(), f, "manual:1", Event{})
	s.cancel()
	start := time.Now()
	s.execute(&r)
	if time.Since(start) > time.Second || r.Status != "failed" {
		t.Fatalf("cancellation ignored: %+v", r)
	}
}
