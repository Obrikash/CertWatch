import type { CheckStatus, Service, Validity } from "./types";

export const validity: Record<
  Validity,
  { label: string; tone: string; color: string }
> = {
  valid: { label: "Действует", tone: "green", color: "#6c9b60" },
  expiring: { label: "Истекает ≤30 дней", tone: "amber", color: "#d3a340" },
  critical: { label: "Осталось ≤7 дней", tone: "red", color: "#db745f" },
  expired: { label: "Срок истёк", tone: "red", color: "#a83e38" },
  not_yet_valid: { label: "Ещё не действует", tone: "blue", color: "#7a8fa5" },
  unknown: { label: "Срок неизвестен", tone: "gray", color: "#c4c9c1" },
};
export const checkLabels: Record<CheckStatus, string> = {
  never_checked: "Не проверен",
  success: "Сертификат получен",
  error: "Ошибка подключения",
};
export function date(value: string | null | undefined, time = false): string {
  if (!value) return "Нет данных";
  return new Intl.DateTimeFormat("ru-RU", {
    day: "2-digit",
    month: "short",
    year: "numeric",
    ...(time ? { hour: "2-digit", minute: "2-digit" } : {}),
  }).format(new Date(value));
}
export function endpoint(s: Service): string {
  return `${s.host.includes(":") ? `[${s.host}]` : s.host}:${s.port}`;
}
export function remaining(s: Service): string {
  const cert = s.current_certificate;
  if (!cert) return "Сертификат пока не получен";
  if (s.validity === "not_yet_valid")
    return `Начнёт действовать ${date(cert.not_before)}`;
  const days = Math.ceil(
    (new Date(cert.not_after).getTime() - Date.now()) / 86_400_000,
  );
  if (s.validity === "expired") return `Истёк ${date(cert.not_after)}`;
  return days <= 1 ? "До окончания меньше суток" : `До окончания ${days} дн.`;
}
export const eventLabels: Record<string, string> = {
  created: "Сервис добавлен",
  updated: "Данные сервиса изменены",
  renewal_started: "Начата работа по замене",
  renewal_updated: "Заметка о замене обновлена",
  certificate_discovered: "Сертификат обнаружен",
  certificate_replaced: "Обнаружена замена сертификата",
  archived: "Сервис архивирован",
};
