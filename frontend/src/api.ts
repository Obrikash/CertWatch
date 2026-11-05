const messages: Record<string, string> = {
  invalid_credentials: "Неверный логин или пароль.",
  unauthorized: "Сессия завершена. Войдите снова.",
  rate_limited: "Слишком много попыток входа. Подождите немного.",
  duplicate_service: "Этот адрес и порт уже есть в реестре, возможно в архиве.",
  archived_service: "Сервис в архиве. Проверки и изменения недоступны.",
  service_busy:
    "Сервис сейчас проверяется. Повторите действие через несколько секунд.",
  cross_origin_request:
    "Откройте приложение по его основному адресу и повторите действие.",
  internal_error:
    "Не удалось сохранить изменения. Проверьте состояние сервиса перед повторной попыткой.",
  not_found: "Сервис не найден.",
};

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
  ) {
    super(message);
  }
}

export async function request<T>(
  path: string,
  method = "GET",
  data?: unknown,
  announceExpiry = true,
): Promise<T> {
  let response: Response;
  try {
    response = await fetch(`/api/v1${path}`, {
      method,
      credentials: "same-origin",
      headers:
        data === undefined ? undefined : { "Content-Type": "application/json" },
      body: data === undefined ? undefined : JSON.stringify(data),
      signal: AbortSignal.timeout(40_000),
    });
  } catch {
    throw new Error(
      "Сервер не отвечает. Проверьте подключение и повторите попытку.",
    );
  }
  if (response.status === 204) return undefined as T;
  const body = await response.json().catch(() => null);
  if (!response.ok) {
    const code = body?.error?.code ?? "unavailable";
    if (response.status === 401 && announceExpiry && path !== "/auth/login") {
      window.dispatchEvent(new Event("session-expired"));
    }
    throw new ApiError(
      response.status,
      code,
      messages[code] ??
        body?.error?.message ??
        "Сервер временно недоступен. Повторите попытку.",
    );
  }
  if (body === null)
    throw new Error("Сервер вернул неожиданный ответ. Повторите попытку.");
  return body as T;
}
