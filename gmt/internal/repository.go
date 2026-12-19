package internal

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/gogu-x/gogs/gmt/gm"
	"github.com/gogu-x/tree/tlog"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type storage struct {
	gmt *mongo.Database
}

// readAll 加载管理记录。
func readAll[T any](ctx context.Context, c *mongo.Collection, opts *options.FindOptionsBuilder) ([]T, error) {
	cur, err := c.Find(ctx, bson.M{}, opts)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := []T{}
	err = cur.All(ctx, &out)
	return out, err
}

// load 启动时恢复区服、任务和近期操作记录。
func (s *GMTActor) load(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	db := s.store
	zones, err := readAll[zone](ctx, db.gmt.Collection("servers"), options.Find())
	if err != nil {
		return err
	}
	for _, z := range zones {
		s.zones[z.ID] = z
	}
	tasks, err := readAll[task](ctx, db.gmt.Collection("tasks"), options.Find())
	if err != nil {
		return err
	}
	records, err := readAll[execution](ctx, db.gmt.Collection("executions"), options.Find())
	if err != nil {
		return err
	}
	byTask := make(map[string]map[int]target)
	for _, record := range records {
		if byTask[record.TaskID] == nil {
			byTask[record.TaskID] = make(map[int]target)
		}
		byTask[record.TaskID][record.Position] = record.Target
	}
	for _, t := range tasks {
		// 旧任务仅在恢复时转换，原预期余额继续随目标发送给游戏服。
		if t.Command == "" && t.LegacyItem > 0 {
			t.Command = fmt.Sprintf("asset.adjust %d %d", t.LegacyItem, t.LegacyDelta)
			t.LegacyItem, t.LegacyDelta = 0, 0
		}
		if t.RowCount > 0 {
			rows := byTask[t.ID]
			if len(rows) != t.RowCount {
				return fmt.Errorf("incomplete GMT executions for %s", t.ID)
			}
			t.Rows = make([]target, t.RowCount)
			for i := range t.Rows {
				row := rows[i]
				if row.ExecutionID == "" || row.ExecutionID != gm.ExecutionID(t.ID, t.Mode, row.SID, row.nodeID(), row.UID) {
					return fmt.Errorf("invalid GMT execution for %s at %d", t.ID, i)
				}
				t.Rows[i] = row
			}
		} else {
			t.Scope, t.Mode = gm.Player, gm.PerPlayer
			for i := range t.Rows {
				row := &t.Rows[i]
				row.ExecutionID = gm.ExecutionID(t.ID, t.Mode, row.SID, 0, row.UID)
			}
		}
		t.recoverDispatch()
		s.tasks[t.ID] = t
	}
	logs, err := readAll[entry](ctx, db.gmt.Collection("audit"), options.Find().SetSort(bson.M{"_id": -1}).SetLimit(300))
	s.logs = logs
	return err
}

// confirmZone 仅清除已同步版本的待推送标记。
func (db *storage) confirmZone(parent context.Context, z zone) error {
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	_, err := db.gmt.Collection("servers").UpdateOne(ctx, bson.M{"_id": z.ID, "version": z.Version}, bson.M{"$set": bson.M{"pending": false}})
	return err
}

// persistZone 在 GMT 区服集合中按版本更新，保留未知的已有字段。
func (db *storage) persistZone(ctx context.Context, z zone, create bool) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	c := db.gmt.Collection("servers")
	if create {
		_, err := c.InsertOne(ctx, z)
		return err
	}
	filter := bson.M{"_id": z.ID, "version": z.Version - 1}
	if z.Version == 1 {
		filter = bson.M{"_id": z.ID, "$or": bson.A{bson.M{"version": 0}, bson.M{"version": bson.M{"$exists": false}}}}
	}
	result, err := c.UpdateOne(ctx, filter, bson.M{"$set": bson.M{"name": z.Name, "endpoint": z.Endpoint, "test": z.Test, "rule": z.Rule, "open": z.Open, "version": z.Version, "pending": true}})
	if err != nil {
		return err
	}
	if result.MatchedCount != 1 {
		return errors.New("stale zone")
	}
	return nil
}

// persistTask 先创建冻结的明细，再写入可调度的主任务。未完成创建的孤立明细不会被调度。
func (s *GMTActor) persistTask(t task) error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	header := t
	if t.RowCount > 0 {
		header.Rows = nil
	}
	db := s.store.gmt
	previous, exists := s.tasks[t.ID]
	if !exists {
		records := make([]execution, len(t.Rows))
		for i, row := range t.Rows {
			records[i] = execution{TaskID: t.ID, Position: i, Target: row}
		}
		if _, err := db.Collection("executions").InsertMany(ctx, records); err != nil {
			return err
		}
		if _, err := db.Collection("tasks").InsertOne(ctx, header); err != nil {
			return err
		}
	} else {
		result, err := db.Collection("tasks").ReplaceOne(ctx, bson.M{"_id": t.ID, "status": previous.Status}, header)
		if err != nil {
			return err
		}
		if result.MatchedCount != 1 {
			return errors.New("stale GMT task")
		}
	}
	s.tasks[t.ID] = t
	return nil
}

// persistExecution 以旧状态为条件写入一条明细，完成时再更新主任务。旧任务继续使用原文档。
func (s *GMTActor) persistExecution(t task, i int) error {
	if t.RowCount == 0 {
		return s.persistTask(t)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	previous := s.tasks[t.ID]
	row := t.Rows[i]
	filter := bson.M{"_id": row.ExecutionID, "task_id": t.ID, "result": previous.Rows[i].Result}
	result, err := s.store.gmt.Collection("executions").ReplaceOne(ctx, filter, execution{TaskID: t.ID, Position: i, Target: row})
	if err != nil {
		return err
	}
	if result.MatchedCount != 1 {
		// 先前的下发登记可能已经写入，但数据库响应在途中超时。只恢复状态，不再次下发。
		if previous.Rows[i].Result == queued {
			return s.reconcileExecution(ctx, previous, i)
		}
		return errors.New("stale GMT execution")
	}
	if previous.Status != t.Status {
		if err := s.persistTask(t); err != nil {
			// 明细已落盘，重启时按明细汇总，不能重新下发。
			tlog.Error("[gmt/persistExecution] 保存汇总状态失败, task=%v err=%v", t.ID, err)
		}
	}
	s.tasks[t.ID] = t
	return nil
}

// reconcileExecution 在条件写入冲突时核对已持久化的明细，避免目标一直卡在待执行状态。
func (s *GMTActor) reconcileExecution(ctx context.Context, t task, i int) error {
	var stored execution
	filter := bson.M{"_id": t.Rows[i].ExecutionID, "task_id": t.ID, "position": i}
	if err := s.store.gmt.Collection("executions").FindOne(ctx, filter).Decode(&stored); err != nil {
		return err
	}
	if stored.Target.Result == sending {
		stored.Target.Result = uncertain
	}

	t.Rows = slices.Clone(t.Rows)
	t.Rows[i] = stored.Target
	t.updateStatus()
	s.tasks[t.ID] = t
	// 调用方仅在本次成功登记后才可发出 RPC。
	return fmt.Errorf("recovered GMT execution %s as %s", stored.Target.ExecutionID, stored.Target.Result)
}

// audit 记录管理操作及结果。
func (s *GMTActor) audit(e entry) {
	tlog.Info("[gmt/audit] 操作记录, type=%s target=%s operator=%s", e.Type, e.Target, e.Operator)
	s.logs = append([]entry{e}, s.logs...)
	if len(s.logs) > 300 {
		s.logs = s.logs[:300]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := s.store.gmt.Collection("audit").InsertOne(ctx, e); err != nil {
		tlog.Error("[gmt/audit] 持久化失败, err=%v", err)
	}
}
