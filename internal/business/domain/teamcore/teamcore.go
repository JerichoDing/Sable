// Package teamcore projects team and desktop-shell state without a renderer.
package teamcore

import (
	"errors"

	"sable/internal/protocol"
	"sable/internal/team"
)

// TranslateTeamError matches the store's actual sentinels (including wrapped
// errors), not their text. Unknown errors retain their diagnostic context.
func TranslateTeamError(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, team.ErrBotConfig):
		return "请检查配置：名称须为 1–40 个字符、工作目录须为绝对路径，角色说明不得超过 32 KB。"
	case errors.Is(err, team.ErrPrivateBot):
		return "私密 Bot 须为普通成员、使用独立工作目录，且不能加入群聊或与其他 Bot 共享目录。"
	case errors.Is(err, team.ErrBotName):
		return "团队中已有同名 Bot，请修改名称后保存。"
	case errors.Is(err, team.ErrForbidden):
		return "当前身份没有权限执行此操作。"
	case errors.Is(err, team.ErrConflict):
		return "配置已发生变化，请刷新后重新编辑。草稿已保留。"
	case errors.Is(err, team.ErrLastMain):
		return "团队必须保留至少一个 Main，请先指定其他 Main。"
	case errors.Is(err, team.ErrBotBusy):
		return "Bot 仍有运行中或结果待确认的任务，请先停止或处理该任务。"
	case errors.Is(err, team.ErrBotHistory):
		return "已有专属会话的 Bot 需要保留身份和工作目录；可复制配置创建新的 Bot。"
	case errors.Is(err, team.ErrBotAutomationHistory):
		return "此 Bot 有关联的定时任务或授权记录，需要保留身份；可复制配置创建新的 Bot。"
	case errors.Is(err, team.ErrCapabilityConfig):
		return "请检查能力定义、名称、Pack 成员和配置大小。名称须为小写字母、数字及单连字符，最多 32 位。"
	case errors.Is(err, team.ErrCapabilityApproval):
		return "所选能力或 Pack 中仍有未批准的 MCP，请先由 Main 核对并批准。草稿已保留。"
	case errors.Is(err, team.ErrCapabilityInUse):
		return "能力仍被 Bot 或 Pack 使用。修改 MCP 执行配置或归档前，请先解除对应引用。"
	case errors.Is(err, team.ErrBotCapabilityHistory):
		return "此 Bot 有能力定义或分配历史，需要保留身份。"
	case errors.Is(err, team.ErrGroupConfig):
		return "请填写 1–80 字的群名称，选择一个群内 Admin 和至少一个其他成员（最多 64 人）。"
	case errors.Is(err, team.ErrGroupBusy):
		return "群内仍有运行中、待投递或结果待确认的任务，请先处理任务后再修改、归档或删除群聊。"
	case errors.Is(err, team.ErrGroupMember):
		return "此 Bot 仍属于群聊，请先在群配置中移除；Admin 需先转交职责。"
	case errors.Is(err, team.ErrGroupPost):
		return "请输入消息（最多 32 KB），并检查 @ 后的完整群成员名称；代码和链接内的 @ 不会点名。"
	case errors.Is(err, team.ErrGoalConfig):
		return "请填写目标标题和说明；阶段计划还需验收条件与有效成员任务。"
	case errors.Is(err, team.ErrGoalState):
		return "目标状态已变化，或此操作不适用于当前阶段。请刷新目标后重试。"
	case errors.Is(err, team.ErrGoalWork):
		return "阶段任务尚未全部完成，或仍有结果待确认，请先处理任务。"
	case errors.Is(err, team.ErrHandoff):
		return "请检查交接目标、任务和请求标识；取消交接需要填写理由。"
	case errors.Is(err, team.ErrAutomation):
		return "请填写任务名称和内容，检查时间、授权目录和取消理由。"
	case errors.Is(err, team.ErrDeliveryStale):
		return "Bot 配置已变化，请重新打开任务核对并保存授权。"
	case errors.Is(err, team.ErrContextBusy):
		return "该任务仍有排队、运行中或结果待确认的记录，请先处理当前记录。"
	case errors.Is(err, team.ErrGoalPaused):
		return "目标已暂停，请先恢复目标再继续执行。"
	case errors.Is(err, team.ErrAutomationPaused):
		return "定时任务已暂停，请先恢复任务再重试。"
	case errors.Is(err, team.ErrHandoffCycle):
		return "交接目标已在上游等待；请完成当前任务，结果会自动返回。"
	case errors.Is(err, team.ErrRestorePending):
		return "团队存储恢复尚未完成，请先继续上次的恢复操作。"
	case errors.Is(err, team.ErrInUse):
		return "团队存储正由其他应用实例使用，请关闭该实例后重试。"
	case errors.Is(err, team.ErrVersion):
		return "当前版本不支持此团队数据库，请使用与数据库兼容的应用版本。"
	case errors.Is(err, team.ErrSecretConfig):
		return team.ErrSecretConfig.Error() // the constraints are already localized by their owner
	case errors.Is(err, team.ErrWakeBudget):
		// The localized diagnostic includes the actual number of allocated wakes.
		return err.Error()
	default:
		return err.Error()
	}
}

// DelegationTone describes meaning, not a theme color or badge component.
type DelegationTone uint8

const (
	DelegationNeutral DelegationTone = iota
	DelegationAccent
	DelegationSuccess
	DelegationDanger
)

type DelegationStatus struct {
	Text               string
	Tone               DelegationTone
	CanStop, CanExpand bool
}

func DelegationMeta(status string) DelegationStatus {
	switch status {
	case protocol.DelegationPending:
		return DelegationStatus{Text: "排队中", CanStop: true}
	case protocol.DelegationRunning:
		return DelegationStatus{Text: "运行中", Tone: DelegationAccent, CanStop: true}
	case protocol.DelegationCompleted:
		return DelegationStatus{Text: "已完成", Tone: DelegationSuccess, CanExpand: true}
	case protocol.DelegationFailed:
		return DelegationStatus{Text: "失败", Tone: DelegationDanger}
	case protocol.DelegationStopped:
		return DelegationStatus{Text: "已停止", Tone: DelegationDanger}
	case protocol.DelegationInterrupted:
		return DelegationStatus{Text: "已中断", Tone: DelegationDanger}
	default:
		return DelegationStatus{Text: status}
	}
}
