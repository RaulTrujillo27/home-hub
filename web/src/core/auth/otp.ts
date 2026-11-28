import { pb } from '../../lib/pb'
import { logout } from './session'

export function normalizeEmail(email: string): string {
  return email.trim().toLowerCase()
}

/** Asks for a login code by email. The answer is the same whether the account exists or not. */
export async function requestCode(email: string): Promise<string> {
  const res = await pb.collection('users').requestOTP(normalizeEmail(email), { requestKey: null })
  return res.otpId
}

/** Exchanges the emailed code for a session (stored by the SDK in pb.authStore). */
export async function verifyCode(otpId: string, code: string): Promise<void> {
  // Never mix a previous user's local data with the new session.
  if (pb.authStore.record) await logout()
  await pb.collection('users').authWithOTP(otpId, code.replace(/\s/g, ''))
}
