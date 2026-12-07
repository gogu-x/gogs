package task

import (
	"sort"

	"github.com/gogu-x/gogs/glconf"
	pb "github.com/gogu-x/gogs/pb/cspb/pb_task"
	tasklib "github.com/gogu-x/tree/task"
)

// BuildList 按分类组装任务状态，category 为 0 时返回全部分类；主线只返回尚未领取的当前任务；调用前先 Refresh。
func BuildList(p Player, category int32) []*pb.TaskState {
	m := p.GetTaskMgr()
	var instances []tasklib.Instance
	for _, current := range []int32{CategoryMain, CategoryDaily, CategoryWeekly} {
		if category != 0 && category != current {
			continue
		}
		for _, instance := range m.GetComponent(current).Snapshot() {
			if current != CategoryMain || instance.GetStatus() != tasklib.Rewarded {
				instances = append(instances, instance)
			}
		}
	}
	sortInstances(instances)
	tasks := make([]*pb.TaskState, 0, len(instances))
	for _, instance := range instances {
		tasks = append(tasks, buildState(instance))
	}
	return tasks
}

// BuildClaimed 返回领取后的任务状态：主线返回下一个主线任务，没有时为空；周期任务返回本任务。
func BuildClaimed(p Player, cfg *glconf.TaskCfg) *pb.TaskState {
	if cfg.GetCategory() == CategoryMain {
		if tasks := BuildList(p, CategoryMain); len(tasks) > 0 {
			return tasks[0]
		}
		return nil
	}
	if instance, ok := p.GetTaskMgr().GetComponent(cfg.GetCategory()).Get(uint64(cfg.GetCfgID())); ok {
		return buildState(instance)
	}
	return nil
}

// buildState 把公共任务实例转换为协议任务状态。
func buildState(instance tasklib.Instance) *pb.TaskState {
	return &pb.TaskState{
		Id:       int32(instance.GetConfigID()),
		Progress: instance.GetProgress(),
		Claimed:  instance.GetStatus() == tasklib.Rewarded,
	}
}

// sortInstances 按任务配置的展示顺序和编号排序。
func sortInstances(instances []tasklib.Instance) {
	sort.Slice(instances, func(i, j int) bool {
		a := glconf.GetTaskCfgNoErr(int32(instances[i].GetConfigID())).GetSort()
		b := glconf.GetTaskCfgNoErr(int32(instances[j].GetConfigID())).GetSort()
		if a != b {
			return a < b
		}
		return instances[i].GetConfigID() < instances[j].GetConfigID()
	})
}
