package robot

import (
	"testing"
	"time"

	pb "github.com/gogu-x/gogs/pb/cspb/pb_battle"
	"github.com/gogu-x/tree"
)

// TestZeroDelayAndPendingAckDoNotBlockOtherUnits 验证零延迟队首和未回执单位不阻挡其他单位独立出手。
func TestZeroDelayAndPendingAckDoNotBlockOtherUnits(t *testing.T) {
	probe := &commandProbe{commands: make(chan *pb.BattleInputReq, 8)}
	target := tree.SpawnOne(probe)
	defer tree.Stop(target)
	const battleID = "zero-delay-pending-ack"
	actor := New(battleID, target, time.Now())
	actor.AddUnit(&pb.BattleControl{UnitId: "pending", BasicSkill: "basic"}, 1, 0, ConfiguredRotation(nil), nil)
	actor.AddUnit(&pb.BattleControl{UnitId: "continuing", BasicSkill: "basic"}, 2, 20, ConfiguredRotation(nil), nil)
	pid := tree.SpawnOne(actor)
	defer tree.Stop(pid)
	deadline := time.After(time.Second)
	next := func() *pb.BattleInputReq {
		t.Helper()
		select {
		case input := <-probe.commands:
			return input
		case <-deadline:
			t.Fatal("未回执单位阻塞了其他单位或零延迟任务未被调度")
			return nil
		}
	}
	first := next()
	if first.GetUnitId() != "pending" || first.GetSequence() != 1 {
		t.Fatalf("零延迟队首未首先出手: %v", first)
	}
	// pending 始终不接收回执；后续单位必须仍能反复出手。
	for sequence := uint64(1); sequence <= 3; sequence++ {
		input := next()
		if input.GetUnitId() != "continuing" || input.GetSequence() != sequence {
			t.Fatalf("等待回执的单位干扰了后续独立动作: %v", input)
		}
		if sequence < 3 {
			if !tree.TrySend(pid, &pb.BattleInputAck{BattleId: battleID, UnitId: "continuing", Sequence: sequence, CurrentMs: int64(sequence) * 20, ReadyMs: int64(sequence+1) * 20}) {
				t.Fatal("无法投递继续行动单位的回执")
			}
		}
	}
}
