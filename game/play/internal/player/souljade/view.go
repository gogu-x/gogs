package souljade

import "github.com/gogu-x/gogs/pb/cspb/pb_souljade"

// PackSlots 按槽位编号组装穿戴关系，空槽位保留在列表中。
func (mgr *Mgr) PackSlots(count int32) []*pb_souljade.SoulJadeSlot {
	slots := mgr.GetSlots()
	viewSlots := make([]*pb_souljade.SoulJadeSlot, 0, count)
	for slot := int32(1); slot <= count; slot++ {
		viewSlots = append(viewSlots, &pb_souljade.SoulJadeSlot{Slot: slot, InstanceId: slots[slot]})
	}
	return viewSlots
}
