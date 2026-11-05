export type Validity =
  "unknown" | "not_yet_valid" | "valid" | "expiring" | "critical" | "expired";
export type CheckStatus = "never_checked" | "success" | "error";
export interface Certificate {
  id: number;
  fingerprint_sha256: string;
  serial_number: string;
  subject: string;
  issuer: string;
  dns_names: string[];
  ip_addresses: string[];
  not_before: string;
  not_after: string;
  first_seen_at: string;
}
export interface Check {
  id: number;
  checked_at: string;
  success: boolean;
  error: string;
  source: "initial" | "manual" | "scheduled";
  certificate_id: number | null;
}
export interface Service {
  id: number;
  name: string;
  host: string;
  port: number;
  owner: string;
  notes: string;
  created_at: string;
  updated_at: string;
  archived_at: string | null;
  renewal_in_progress: boolean;
  renewal_note: string;
  current_certificate: Certificate | null;
  last_check: Check | null;
  last_success_at: string | null;
  validity: Validity;
  check_status: CheckStatus;
}
export interface LifecycleEvent {
  id: number;
  kind: string;
  note: string;
  created_at: string;
  previous_certificate_id: number | null;
  certificate_id: number | null;
}
export interface Dashboard {
  total_services: number;
  by_validity: Record<Validity, number>;
  by_check_status: Record<CheckStatus, number>;
  renewal_in_progress: number;
}
export interface ServicePage {
  items: Service[];
  total: number;
  limit: number;
  offset: number;
}
export interface HistoryPage<T> {
  items: T[];
  limit: number;
  offset: number;
  has_more: boolean;
}
export interface ServiceResponse {
  service: Service;
  warning?: string;
}
