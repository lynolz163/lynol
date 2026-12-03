import { http } from "@/lib/api";

export const OWNER_DISPATCH_BATCH_LIMIT = 1000;

export interface OwnerDispatchScope {
  scope: "tasks" | "all_open";
  task_ids: number[];
  channel_id: number;
}

export interface OwnerDispatchFinding {
  dispatched_at: string | null;
  id: number;
  task_id: number;
  task_name: string;
  name: string;
  vulnclass: string;
  severity: string;
  summary: string;
  status: string;
  assets: string[];
  contact_name: string;
}

export interface OwnerDispatchPreview extends OwnerDispatchScope {
  max_findings_per_batch: number;
  fingerprint: string;
  total: number;
  eligible: number;
  excluded: number;
  missing_email: (Pick<
    OwnerDispatchFinding,
    "id" | "task_id" | "task_name" | "name" | "severity" | "status" | "contact_name"
  > & {
    reason: string;
  })[];
  groups: {
    name: string;
    email: string;
    findings: OwnerDispatchFinding[];
    severity_counts: Record<string, number>;
  }[];
}

export interface OwnerDispatchRecipient {
  id: number;
  name: string;
  email: string;
  findings: OwnerDispatchFinding[];
  state: "pending" | "sending" | "sent" | "failed" | "skipped";
  attempts: number;
  last_error: string;
  sent_at: string | null;
}

export interface OwnerDispatchBatch {
  id: number;
  scope: OwnerDispatchScope["scope"];
  task_ids: number[];
  channel_id: number | null;
  channel_name: string;
  created_at: string;
  recipients: OwnerDispatchRecipient[];
  total: number;
  recipient_count: number;
}

export interface OwnerDispatchOptions {
  channels: { id: number; name: string }[];
  tasks: { id: number; name: string; status: string }[];
  notify_enabled: boolean;
}

const endpoint = "/finding-owner-dispatch";

export const ownerDispatchAPI = {
  options: () => http<OwnerDispatchOptions>(`${endpoint}/options`, { signal: AbortSignal.timeout(30_000) }),
  preview: (input: OwnerDispatchScope) =>
    http<OwnerDispatchPreview>(`${endpoint}/preview`, {
      method: "POST",
      body: JSON.stringify(input),
      signal: AbortSignal.timeout(30_000),
    }),
  send: (input: OwnerDispatchScope & { fingerprint: string; request_key: string; selected_finding_ids: number[] }) =>
    http<OwnerDispatchBatch>(endpoint, {
      method: "POST",
      body: JSON.stringify(input),
      signal: AbortSignal.timeout(30_000),
    }),
  list: (taskID?: number) =>
    http<{ items: OwnerDispatchBatch[] }>(`${endpoint}${taskID ? `?task_id=${taskID}` : ""}`, {
      signal: AbortSignal.timeout(30_000),
    }),
  get: (id: number) => http<OwnerDispatchBatch>(`${endpoint}/${id}`, { signal: AbortSignal.timeout(30_000) }),
  retry: (id: number) =>
    http<OwnerDispatchBatch>(`${endpoint}/${id}/retry`, {
      method: "POST",
      body: "{}",
      signal: AbortSignal.timeout(30_000),
    }),
};
