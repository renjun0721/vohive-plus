package api

import (
	"context"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/yibaiba/hideck/internal/automation"
	"github.com/yibaiba/hideck/internal/db"
	"github.com/yibaiba/hideck/internal/workflow"
	"github.com/yibaiba/hideck/pkg/logger"
	"gorm.io/gorm"
	"net/http"
	"strconv"
	"time"
)

func (s *Server) initializeWorkflows() {
	if db.DB == nil || s.pool == nil {
		return
	}
	service, err := workflow.Start(db.DB, workflow.Hooks{
		Notify: func(ctx context.Context, text string) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if s.notifyMgr == nil {
				return errors.New("通知服务不可用")
			}
			s.notifyMgr.NotifyRaw(text)
			return nil
		},
		Task: s.executeWorkflowTask,
		InitialCursor: func(ctx context.Context) (uint64, error) {
			var id uint64
			err := db.DB.WithContext(ctx).Model(&db.SMS{}).Select("COALESCE(MAX(id),0)").Scan(&id).Error
			return id, err
		},
		Messages: func(ctx context.Context, after uint64) ([]workflow.Event, error) {
			rows := []db.SMS{}
			err := db.DB.WithContext(ctx).Where("id > ? AND type = 1 AND incomplete = ?", after, false).Where("NOT EXISTS (SELECT 1 FROM personal_workflow_state WHERE key = 'sms_seen:' || sms.id)").Order("id").Limit(100).Find(&rows).Error
			if err != nil {
				return nil, err
			}
			events := make([]workflow.Event, 0, len(rows))
			for _, m := range rows {
				e := workflow.Event{ID: uint64(m.ID), Sender: m.Sender, Content: m.Content}
				for _, w := range s.pool.GetAllWorkers() {
					if (m.ICCID != "" && w.CurrentICCID() == m.ICCID) || (m.IMSI != "" && w.GetIMSI() == m.IMSI) {
						e.DeviceID = w.ID
						break
					}
				}
				events = append(events, e)
			}
			return events, nil
		},
		OnError: func(err error) { logger.Error("个人工作流执行异常", "err", err) },
	})
	if err != nil {
		logger.Error("个人工作流初始化失败", "err", err)
		return
	}
	s.workflows = service
}
func (s *Server) executeWorkflowTask(ctx context.Context, id uint64) error {
	if s.automaticTasks == nil {
		return errors.New("定时任务服务不可用")
	}
	run, err := s.automaticTasks.RunNow(ctx, id)
	if err != nil {
		return err
	}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		rows, _, err := s.automaticTasks.ListRuns(ctx, id, 200, 0)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if row.ID != run.ID {
				continue
			}
			switch row.Status {
			case automation.RunStatusSuccess:
				return nil
			case automation.RunStatusFailed:
				return fmt.Errorf("任务执行失败：%s", row.Error)
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("等待任务结果超时或已取消；任务可能仍在运行，不会自动重试：%w", ctx.Err())
		case <-ticker.C:
		}
	}
}
func (s *Server) registerWorkflowRoutes(api *gin.RouterGroup) {
	api.GET("/workflows", s.workflowList)
	api.POST("/workflows", s.workflowSave)
	api.PUT("/workflows/:flow_id", s.workflowSave)
	api.DELETE("/workflows/:flow_id", s.workflowDelete)
	api.POST("/workflows/:flow_id/actions/run", s.workflowRun)
	api.GET("/workflow-runs", s.workflowRuns)
}
func (s *Server) requireWorkflows(c *gin.Context) bool {
	if s.workflows == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "工作流服务暂不可用"})
		return false
	}
	return true
}
func workflowID(c *gin.Context) (uint64, bool) {
	id, err := strconv.ParseUint(c.Param("flow_id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(400, gin.H{"error": "工作流编号无效"})
		return 0, false
	}
	return id, true
}
func workflowError(c *gin.Context, err error) {
	code := 400
	if errors.Is(err, gorm.ErrRecordNotFound) {
		code = 404
	}
	c.JSON(code, gin.H{"error": err.Error()})
}
func (s *Server) workflowList(c *gin.Context) {
	if !s.requireWorkflows(c) {
		return
	}
	rows, err := s.workflows.List(c.Request.Context())
	if err != nil {
		workflowError(c, err)
		return
	}
	c.JSON(200, gin.H{"workflows": rows})
}
func (s *Server) workflowSave(c *gin.Context) {
	if !s.requireWorkflows(c) {
		return
	}
	var d workflow.Definition
	if err := c.ShouldBindJSON(&d); err != nil {
		c.JSON(400, gin.H{"error": "工作流格式无效"})
		return
	}
	var id uint64
	if c.Param("flow_id") != "" {
		var ok bool
		id, ok = workflowID(c)
		if !ok {
			return
		}
	}
	f, err := s.workflows.Save(c.Request.Context(), id, d)
	if err != nil {
		workflowError(c, err)
		return
	}
	c.JSON(200, f)
}
func (s *Server) workflowDelete(c *gin.Context) {
	if !s.requireWorkflows(c) {
		return
	}
	id, ok := workflowID(c)
	if !ok {
		return
	}
	if err := s.workflows.Delete(c.Request.Context(), id); err != nil {
		workflowError(c, err)
		return
	}
	c.JSON(200, gin.H{"status": "ok"})
}
func (s *Server) workflowRun(c *gin.Context) {
	if !s.requireWorkflows(c) {
		return
	}
	id, ok := workflowID(c)
	if !ok {
		return
	}
	r, err := s.workflows.Manual(c.Request.Context(), id)
	if err != nil {
		workflowError(c, err)
		return
	}
	c.JSON(202, r)
}
func (s *Server) workflowRuns(c *gin.Context) {
	if !s.requireWorkflows(c) {
		return
	}
	var id uint64
	if value := c.Query("flow_id"); value != "" {
		var err error
		id, err = strconv.ParseUint(value, 10, 64)
		if err != nil {
			c.JSON(400, gin.H{"error": "工作流编号无效"})
			return
		}
	}
	rows, err := s.workflows.Runs(c.Request.Context(), id)
	if err != nil {
		workflowError(c, err)
		return
	}
	c.JSON(200, gin.H{"runs": rows})
}
