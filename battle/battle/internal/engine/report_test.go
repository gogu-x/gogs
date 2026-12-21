package engine

import (
	"testing"

	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
)

// TestBattleReportJoin 验证增援成功后战报、状态编号与计时均接续主战场，快照查询不消费事件。
func TestBattleReportJoin(t *testing.T) {
	setup := testSetup()
	setup.Rules.MaxDurationMS = 300
	setup.Units[0].InitialStatus = []StatusConfig{{ID: "first", DurationMS: 250}}
	b, err := NewBattle(setup)
	if err != nil {
		t.Fatal(err)
	}
	b.AdvanceClock(50)
	ally := setup.Units[0]
	ally.InstanceID = "ally"
	ally.InitialStatus = []StatusConfig{{ID: "second", DurationMS: 100}}
	if err := b.AddAttacker(ally, true); err != nil {
		t.Fatal(err)
	}
	if seq, now := b.SnapshotCursor(); seq != 3 || now != 50 {
		t.Fatalf("快照对应的战报边界异常 %d %d", seq, now)
	}
	statuses := b.StatusSnapshot()
	if len(statuses) != 2 || statuses[0].GetInstanceId() != 1 || statuses[1].GetInstanceId() != 2 ||
		statuses[1].GetUnitId() != "ally" || statuses[1].GetExpireMs() != 150 {
		t.Fatalf("增援状态的编号或到期时间异常 %v", statuses)
	}
	joined := b.Flush()
	if len(joined) != 3 || joined[1].GetType() != pb.BattleEventType_BATTLE_EVENT_TYPE_UNIT_JOINED ||
		joined[2].GetStatusInstanceId() != statuses[1].GetInstanceId() {
		t.Fatalf("增援战报未按顺序合入 %v", joined)
	}
	expired := b.AdvanceClock(300)
	if len(expired) != 2 || expired[0].GetElapsedMs() != 150 || expired[0].GetStatusId() != "second" ||
		expired[1].GetElapsedMs() != 250 || expired[1].GetStatusId() != "first" || len(b.StatusSnapshot()) != 0 {
		t.Fatalf("状态任务与快照不一致 %v", expired)
	}
	// 调用方在已返回的批次上追加内容，不得覆盖随后生成的战报。
	extended := append(joined, &pb.BattleEvent{})
	if extended[3] == expired[0] || expired[0].GetSequence() != 4 {
		t.Fatal("前一批事件的追加覆盖了下一批战报")
	}
	result, err := b.Finalize()
	if err != nil {
		t.Fatal(err)
	}
	end := b.Flush()
	if len(end) != 1 || end[0].GetType() != pb.BattleEventType_BATTLE_EVENT_TYPE_BATTLE_ENDED || len(result.Events) != 6 {
		t.Fatalf("增量终局事件与全量战报不一致 %v %v", end, result.Events)
	}
	for i, event := range result.Events {
		if event.GetSequence() != uint64(i+1) {
			t.Fatalf("第 %d 条战报序号错误 %v", i+1, event)
		}
	}
	checksum, err := resultChecksum(result)
	if err != nil || result.Checksum != checksum {
		t.Fatalf("回放校验值与完整战报不符 %q %v", checksum, err)
	}
}
