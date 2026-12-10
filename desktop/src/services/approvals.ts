import type { SessionManagerContextType } from '../components/session/SessionManager'

export const PLAN_REVIEW_MARKER = '[PLAN_REVIEW]'

type ApprovalRequest = NonNullable<SessionManagerContextType['confirmRequest']>

export function isUnresolvedApproval(request: ApprovalRequest | null | undefined): request is ApprovalRequest {
  return Boolean(request?.id && request.status !== 'timed-out')
}
