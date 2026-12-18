package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"x-ui/backend/model"
)

const trafficResetInterval = time.Minute

// trafficSchedule 是计算下次清零流量时间所需的当前时间和时区
type trafficSchedule struct {
	now time.Time
	loc *time.Location
}

// newTrafficSchedule 在调用方的事务内读取设置中的时区
func newTrafficSchedule(tx *gorm.DB, now time.Time) (trafficSchedule, error) {
	var settings Settings
	if err := settings.load(tx); err != nil {
		return trafficSchedule{}, err
	}
	loc, err := settings.location()
	if err != nil {
		return trafficSchedule{}, fmt.Errorf("设置中的时区 %q: %w", settings.Timezone, err)
	}
	return trafficSchedule{now: now, loc: loc}, nil
}

// replan 重新计算套餐全部用户下次清零的时间，不清零流量
func (t trafficSchedule) replan(tx *gorm.DB, plan *model.Plan) error {
	var users []model.User
	err := tx.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).
		Select("id", "expire_at", "created_at", "traffic_reset_at").Where("plan_id = ?", plan.ID).Find(&users).Error
	if err != nil {
		return err
	}
	for i := range users {
		u := &users[i]
		u.ScheduleTrafficReset(plan, t.now, t.loc)
		if err := tx.Model(u).UpdateColumn("traffic_reset_at", u.TrafficResetAt).Error; err != nil {
			return err
		}
	}
	return nil
}

// TrafficResetWorker 在 TrafficResetAt 到达后清零用户的已用流量
type TrafficResetWorker struct {
	db  *gorm.DB
	now func() time.Time
}

func NewTrafficResetWorker(db *gorm.DB, now func() time.Time) *TrafficResetWorker {
	return &TrafficResetWorker{db: db, now: now}
}

// Run 在 ctx 结束前，启动时和每隔 trafficResetInterval 各检查一次
func (w *TrafficResetWorker) Run(ctx context.Context) {
	ticker := time.NewTicker(trafficResetInterval)
	defer ticker.Stop()
	for {
		if err := w.runDue(ctx); err != nil {
			log.Printf("自动重置流量: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// runDue 清零所有到时间的用户，每个用户一个事务，失败的和中途退出后剩下的下次继续
func (w *TrafficResetWorker) runDue(ctx context.Context) error {
	var ids []uint
	if err := w.db.Model(&model.User{}).Where("traffic_reset_at <= ?", w.now()).Order("id").Pluck("id", &ids).Error; err != nil {
		return err
	}
	var errs []error
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		if err := w.reset(id); err != nil {
			errs = append(errs, fmt.Errorf("用户 %d: %w", id, err))
		}
	}
	return errors.Join(errs...)
}

func (w *TrafficResetWorker) reset(id uint) error {
	return w.db.Transaction(func(tx *gorm.DB) error {
		schedule, err := newTrafficSchedule(tx, w.now())
		if err != nil {
			return err
		}
		// 查询之后用户可能已被删除，或改成了不清零
		var user model.User
		err = tx.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).Where("traffic_reset_at <= ?", schedule.now).First(&user, id).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		var plan model.Plan
		if err := tx.First(&plan, user.PlanID).Error; err != nil {
			return err
		}
		user.TrafficResetAt = nil
		user.ScheduleTrafficReset(&plan, schedule.now, schedule.loc)
		return tx.Model(&user).Updates(map[string]any{"traffic_up": 0, "traffic_down": 0, "traffic_reset_at": user.TrafficResetAt}).Error
	})
}
