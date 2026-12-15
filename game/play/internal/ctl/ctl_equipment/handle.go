package ctl_equipment

import (
	"github.com/gogu-x/gogs/game/play/internal/core"
	"github.com/gogu-x/gogs/game/play/internal/logic/equipment"
	"github.com/gogu-x/gogs/pb/cspb/pb_common"
	"github.com/gogu-x/gogs/pb/cspb/pb_equipment"
	"github.com/gogu-x/tree/tlog"
)

// Register 注册装备模块的全部客户端消息。
func Register(actor *core.PlayerActor) {
	core.RegisterPlayerMsg(actor, (*pb_equipment.GetRoleEquipmentReq)(nil), OnGetRoleEquipment)
	core.RegisterPlayerMsg(actor, (*pb_equipment.ChangeRoleEquipmentReq)(nil), OnChangeRoleEquipment)
}

// OnGetRoleEquipment 返回角色当前装备数据，失败时只返回错误码。
func OnGetRoleEquipment(ctx *core.Context, req *pb_equipment.GetRoleEquipmentReq) {
	uid := ctx.PlayerID()
	ack := &pb_equipment.GetRoleEquipmentAck{RequestId: req.GetRequestId()}
	if ack.Data, ack.Code = equipment.BuildData(ctx.GetPlayer()); ack.Code != pb_common.ErrCode_OK {
		ack.Data = nil
		tlog.Log.Error("[ctl_equipment/OnGetRoleEquipment] 组装装备数据失败, pid=%v code=%v", uid, ack.Code)
	}
	ctx.CastPlayerMsg(uid, ack)
}

// OnChangeRoleEquipment 校验并穿戴或卸下指定槽位的装备，成功时返回最新装备数据，失败时只返回错误码。
func OnChangeRoleEquipment(ctx *core.Context, req *pb_equipment.ChangeRoleEquipmentReq) {
	uid := ctx.PlayerID()
	p := ctx.GetPlayer()
	slot, equipmentID := int32(req.GetSlot()), req.GetEquipmentId()
	ack := &pb_equipment.ChangeRoleEquipmentAck{RequestId: req.GetRequestId()}

	if ack.Code = equipment.Change(p, slot, equipmentID); ack.Code != pb_common.ErrCode_OK {
		tlog.Log.Error("[ctl_equipment/OnChangeRoleEquipment] 换装校验失败, pid=%v slot=%v equipment=%v code=%v", uid, slot, equipmentID, ack.Code)
		ctx.CastPlayerMsg(uid, ack)
		return
	}
	if ack.Data, ack.Code = equipment.BuildData(p); ack.Code != pb_common.ErrCode_OK {
		ack.Data = nil
		tlog.Log.Error("[ctl_equipment/OnChangeRoleEquipment] 组装装备数据失败, pid=%v code=%v", uid, ack.Code)
		ctx.CastPlayerMsg(uid, ack)
		return
	}
	ctx.CastPlayerMsg(uid, ack)
	tlog.Log.Info("[ctl_equipment/OnChangeRoleEquipment] 换装成功, pid=%v slot=%v equipment=%v", uid, slot, equipmentID)
}
