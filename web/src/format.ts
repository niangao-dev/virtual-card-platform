import { ApiError } from '@/api/client'

const full = new Intl.DateTimeFormat('zh-CN', {
  timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23',
})
export const dateTime = (v: string) => full.format(new Date(v))

export const ledgerKinds: Record<string, string> = {
  deposit: '充值入账', card_open: '开卡扣款', card_topup: '卡片充值', card_refund: '卡片退款', withdrawal: '提现',
  freeze: '资金冻结', unfreeze: '资金解冻', adjustment: '余额调整', risk_seize: '风控没收', risk_return: '风控退还',
}
export const txKinds: Record<string, string> = {
  authorization: '消费授权', settlement: '清算', refund: '退款', reversal: '撤销', chargeback: '拒付',
}
export const txStatuses: Record<string, string> = { settled: '已完成', declined: '失败', pending: '处理中' }
export const cardStatuses: Record<string, string> = { active: '正常', frozen: '已冻结', deleted: '已销卡' }
export const accountStatuses = {
  active: { tag: '可用', text: '账户可正常使用' },
  restricted: { tag: '受限', text: '账户已被风控限制，不能开卡' },
  banned: { tag: '已封禁', text: '账户已被封禁' },
}

export const signed = (v: string) => (v.startsWith('-') ? v : `+${v}`)
export const errorText = (e: unknown) => (e instanceof ApiError ? e.message : '网络异常，请稍后重试')

/** 只用于显示合计；按分累加，避免小数误差。 */
export const cents = (v: string) => Math.round(Number(v) * 100)
export const fromCents = (n: number) => (n / 100).toFixed(2)
/** 状态标签的颜色：完成为绿、失败为红、处理中为黄。 */
export const statusTone = (s: string) => (s === 'declined' || s === 'failed' ? 'bad' : s === 'pending' ? 'wait' : '')
