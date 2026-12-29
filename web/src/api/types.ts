export interface User {
  id: number
  email: string
  username: string
  inviteCode: string
}

export interface Health {
  cardsOpened: number
  transactions: number
  settled: number
  declined: number
  pending: number
}

export interface TrendDay {
  day: string
  income: string
  expense: string
}

/** 金额都是两位小数的字符串，只用于显示，不在前端做加减。 */
export interface Dashboard {
  available: string
  frozen: string
  cardBalance: string
  totalDeposit: string
  totalSpend: string
  totalFee: string
  cardsActive: number
  cardsTotal: number
  healthAll: Health
  healthMonth: Health
  recent: { id: number; kind: string; amount: string; createdAt: string }[]
  trend: TrendDay[]
  latestCard: { id: number; bin: string; last4: string; holder: string; status: string } | null
  invitedPeople: number
}

export interface Me extends User {
  status: 'active' | 'restricted' | 'banned'
  available: string
}

export interface Announcement {
  id: number
  title: string
  body: string
  unread: boolean
  createdAt: string
}

export interface Tier {
  name: string
  percent: number
  effect: string
}

export interface Risk {
  enforced: boolean
  minSamples: number
  status: Me['status']
  stats: { settled: number; declined: number; refunds: number }
  failureTiers: Tier[]
  refundTiers: Tier[]
  events: { id: number; action: string; reason: string; seized: string; createdAt: string }[]
}

export interface Page<T> {
  list: T[]
  total: number
}

export interface LedgerRow {
  id: number
  kind: string
  refNo: string
  availableDelta: string
  frozenDelta: string
  balance: string
  createdAt: string
}

export interface TransactionRow {
  id: number
  card: string
  kind: string
  status: string
  amount: string
  fee: string
  currency: string
  merchant: string
  createdAt: string
}

export interface CardRow {
  id: number
  bin: string
  last4: string
  holder: string
  status: string
  balance: string
  network: string
  note: string
  managed: boolean
  createdAt: string
}

export interface CardOp {
  id: number
  cardId: number
  card: string
  kind: 'topup' | 'refund' | 'delete'
  amount: string
  credited: string
  status: 'pending' | 'success' | 'failed'
  message: string
  createdAt: string
}

export interface CardOrder {
  id: number
  productCode: string
  amount: string
  fee: string
  status: string
  message: string
  createdAt: string
}

export interface Product {
  code: string
  bin: string
  network: string
  area: string
  remaining: number | null
  min: string
}

export interface ExactOrder {
  id: number
  chain: string
  address: string
  payAmount: string
  paid: boolean
  expired: boolean
  createdAt: string
  expiresAt: string
}

export interface Deposit {
  exact: { id: string; name: string; contract: string; fixedFee: string; confirmations: number }[]
  orders: ExactOrder[]
  enabled: boolean
  address?: string
  min: string
  feePercent: string
  chains: { id: string; name: string; contract: string; confirmations: number }[]
  deposits: { chain: string; txHash: string; amount: string; credited: boolean; createdAt: string }[]
}
