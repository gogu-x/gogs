package internal

import (
	"context"
	"errors"
	"fmt"
	"time"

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
	for _, t := range tasks {
		// 旧任务仅在恢复时转换，原预期余额继续随目标发送给游戏服。
		if t.Command == "" && t.LegacyItem > 0 {
			t.Command = fmt.Sprintf("asset.adjust %d %d", t.LegacyItem, t.LegacyDelta)
			t.LegacyItem, t.LegacyDelta = 0, 0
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

// persistTask 在下发前保存任务及逐角色执行状态。
func (s *GMTActor) persistTask(t task) error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	_, err := s.store.gmt.Collection("tasks").ReplaceOne(ctx, bson.M{"_id": t.ID}, t, options.Replace().SetUpsert(true))
	if err == nil {
		s.tasks[t.ID] = t
	}
	return err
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
