import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import App, { Login } from "./App";
import { ServiceForm } from "./components";
import { ServiceDetail } from "./pages";
import { request } from "./api";
import type { Service } from "./types";

const service: Service = {
  id: 1,
  name: "Основной сайт",
  host: "example.org",
  port: 443,
  owner: "Команда",
  notes: "Заметка",
  created_at: "2026-10-01T10:00:00Z",
  updated_at: "2026-11-03T10:00:00Z",
  archived_at: null,
  renewal_in_progress: true,
  renewal_note: "Задача 123",
  validity: "critical",
  check_status: "error",
  current_certificate: {
    id: 7,
    fingerprint_sha256: "a".repeat(64),
    serial_number: "123abc",
    subject: "CN=example.org",
    issuer: "CN=Test issuer",
    dns_names: ["example.org"],
    ip_addresses: [],
    not_before: "2026-10-01T10:00:00Z",
    not_after: "2026-11-08T10:00:00Z",
    first_seen_at: "2026-10-01T10:00:00Z",
  },
  last_success_at: "2026-11-02T10:00:00Z",
  last_check: {
    id: 9,
    checked_at: "2026-11-03T10:00:00Z",
    success: false,
    error: "TLS retrieval: connection refused",
    source: "manual",
    certificate_id: null,
  },
};
function json(data: unknown, status = 200) {
  return new Response(JSON.stringify(data), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

describe("MVP browser workflows", () => {
  it("shows a failed login and preserves the login for retry", async () => {
    const fetch = vi
      .fn()
      .mockResolvedValue(json({ error: { code: "invalid_credentials" } }, 401));
    vi.stubGlobal("fetch", fetch);
    const onLogin = vi.fn();
    render(<Login onLogin={onLogin} />);
    const user = userEvent.setup();
    await user.type(screen.getByLabelText("Логин"), "administrator");
    await user.type(screen.getByLabelText("Пароль"), "wrong-password");
    await user.click(screen.getByRole("button", { name: "Войти в систему" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Неверный логин или пароль",
    );
    expect(screen.getByLabelText("Логин")).toHaveValue("administrator");
    expect(onLogin).not.toHaveBeenCalled();
    expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual({
      username: "administrator",
      password: "wrong-password",
    });
  });

  it("keeps entered service data after a duplicate error and allows retry", async () => {
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(
        json({ error: { code: "duplicate_service" } }, 409),
      )
      .mockResolvedValueOnce(json({ service }));
    vi.stubGlobal("fetch", fetch);
    const onSaved = vi.fn();
    const user = userEvent.setup();
    render(<ServiceForm onClose={vi.fn()} onSaved={onSaved} />);
    await user.type(screen.getByLabelText("Название"), "Наш сайт");
    await user.type(
      screen.getByLabelText("Домен или IP", { exact: false }),
      "example.org",
    );
    await user.click(
      screen.getByRole("button", { name: "Добавить и проверить" }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Этот адрес и порт уже есть в реестре",
    );
    expect(screen.getByLabelText("Название")).toHaveValue("Наш сайт");
    expect(onSaved).not.toHaveBeenCalled();
    await user.click(
      screen.getByRole("button", { name: "Добавить и проверить" }),
    );
    await waitFor(() => expect(onSaved).toHaveBeenCalledWith({ service }));
    expect(JSON.parse(fetch.mock.calls[1][1].body)).toMatchObject({
      name: "Наш сайт",
      host: "example.org",
      port: 443,
    });
  });

  it("shows a failed connection separately from the last certificate and renewal work", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn((url: string) =>
        Promise.resolve(
          json(
            url.includes("/checks")
              ? { items: [], has_more: false }
              : { service },
          ),
        ),
      ),
    );
    render(<ServiceDetail id={1} revision={0} onChanged={vi.fn()} />);
    expect(
      await screen.findByText("Последняя проверка не удалась"),
    ).toBeInTheDocument();
    expect(
      screen.getByText("TLS retrieval: connection refused"),
    ).toBeInTheDocument();
    expect(screen.getByText("Осталось ≤7 дней")).toBeInTheDocument();
    expect(screen.getByText("Задача 123")).toBeInTheDocument();
    expect(screen.getByText("a".repeat(64))).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Проверить сейчас" }),
    ).toBeEnabled();
  });

  it("preserves history access but hides mutation controls for archived services", async () => {
    const archived = { ...service, archived_at: "2026-11-03T11:00:00Z" };
    vi.stubGlobal(
      "fetch",
      vi.fn((url: string) =>
        Promise.resolve(
          json(
            url.includes("/checks")
              ? { items: [], has_more: false }
              : { service: archived },
          ),
        ),
      ),
    );
    render(<ServiceDetail id={1} revision={0} onChanged={vi.fn()} />);
    expect(await screen.findByText("Сервис в архиве")).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Проверить сейчас" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Изменить" }),
    ).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Сертификаты" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "События" })).toBeEnabled();
  });

  it("returns to login when an authenticated API request reports session expiry", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn((url: string) => {
        if (url.endsWith("/auth/me"))
          return Promise.resolve(json({ username: "admin" }));
        if (url.endsWith("/dashboard"))
          return Promise.resolve(
            json({
              total_services: 0,
              renewal_in_progress: 0,
              by_validity: {
                valid: 0,
                expiring: 0,
                critical: 0,
                expired: 0,
                not_yet_valid: 0,
                unknown: 0,
              },
              by_check_status: { success: 0, error: 0, never_checked: 0 },
            }),
          );
        return Promise.resolve(json({ items: [], total: 0 }));
      }),
    );
    render(<App />);
    expect(
      await screen.findByRole("heading", {
        name: "Сертификаты под контролем.",
      }),
    ).toBeInTheDocument();
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(json({ error: { code: "unauthorized" } }, 401)),
    );
    await expect(request("/services")).rejects.toThrow("Сессия завершена");
    expect(
      await screen.findByRole("heading", { name: "Добро пожаловать" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent("Сессия завершена");
    expect(
      screen.queryByRole("heading", { name: "Сертификаты под контролем." }),
    ).not.toBeInTheDocument();
  });
});
