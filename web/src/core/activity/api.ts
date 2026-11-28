import { infiniteQueryOptions } from '@tanstack/react-query'
import type { RecordModel } from 'pocketbase'
import { pb } from '../../lib/pb'
import { activityKey, type HubModule } from '../../modules/contract'
import { isUnexpected } from '../auth/errors'
import { moduleName } from '../shell/modules'

export type ActivityEvent = RecordModel & {
  household: string
  actor: string
  /** '' for core events. */
  module_id: string
  action: string
  ref_collection: string
  ref_id: string
  /** Spanish, "Ha …", written by the server with data the household can see. */
  summary: string
  created: string
  expand?: { actor?: RecordModel & { name?: string } }
}

export const ACTIVITY_PAGE_SIZE = 20

/** The household's events, newest first, page by page ("Ver más"). */
export const activityQuery = (householdId: string) =>
  infiniteQueryOptions({
    queryKey: activityKey(householdId),
    queryFn: ({ pageParam }) =>
      pb.collection('activity').getList<ActivityEvent>(pageParam, ACTIVITY_PAGE_SIZE, {
        filter: pb.filter('household = {:householdId}', { householdId }),
        sort: '-created',
        expand: 'actor',
        requestKey: null,
      }),
    initialPageParam: 1,
    getNextPageParam: (last) => (last.page < last.totalPages ? last.page + 1 : undefined),
    retry: (count, err) => isUnexpected(err) && count < 1,
    throwOnError: (err) => isUnexpected(err),
  })

/** Text of an event; module (de)activations name the module by its manifest, not its id. */
export function eventText(e: ActivityEvent, manifests: HubModule[]): string {
  if (e.module_id === '' && e.ref_collection === 'modules') {
    const name = moduleName(e.ref_id, manifests)
    if (e.action === 'module_enabled') return `Ha activado el módulo «${name}»`
    if (e.action === 'module_disabled') return `Ha desactivado el módulo «${name}»`
  }
  return e.summary
}
