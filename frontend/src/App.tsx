import { useEffect, useState, type FormEvent } from "react";
import {
  ArrowRight,
  Check,
  LayoutDashboard,
  LoaderCircle,
  LockKeyhole,
  LogOut,
  Server,
  ShieldCheck,
  X,
} from "lucide-react";
import { request } from "./api";
import { Brand, Busy, ErrorNotice, ServiceForm } from "./components";
import { Overview, Registry, ServiceDetail } from "./pages";

export function Login({
  onLogin,
  notice = "",
}: {
  onLogin: (username: string) => void;
  notice?: string;
}) {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    setPending(true);
    setError("");
    try {
      const result = await request<{ username: string }>(
        "/auth/login",
        "POST",
        { username: form.get("username"), password: form.get("password") },
      );
      onLogin(result.username);
    } catch (error) {
      setError((error as Error).message);
    } finally {
      setPending(false);
    }
  }
  return (
    <main className="login-layout">
      <section className="login-story">
        <Brand />
        <div className="login-story-content">
          <span className="login-kicker">
            <span />
            ЖИЗНЕННЫЙ ЦИКЛ СЕРТИФИКАТОВ
          </span>
          <h1>
            Один взгляд.
            <br />
            Все сроки
            <br />
            <em>под контролем.</em>
          </h1>
          <p>
            Наблюдайте за TLS-сертификатами, замечайте проблемы вовремя и
            сохраняйте историю каждой замены.
          </p>
          <div className="login-proof">
            <ShieldCheck size={20} />
            <span>Сервисы · Мониторинг · История</span>
          </div>
        </div>
        <div className="login-footer">
          CertWatch<span>Ваш реестр доверенной инфраструктуры</span>
        </div>
      </section>
      <section className="login-form-side">
        <div className="login-form-wrap">
          <span className="login-lock">
            <LockKeyhole size={23} />
          </span>
          <div className="eyebrow">РАБОЧЕЕ ПРОСТРАНСТВО</div>
          <h2>Добро пожаловать</h2>
          <p>Войдите, чтобы открыть реестр сервисов.</p>
          {notice && (
            <div className="session-notice" role="status">
              {notice}
            </div>
          )}
          <form onSubmit={submit}>
            <fieldset disabled={pending}>
              <label>
                Логин
                <input
                  name="username"
                  autoComplete="username"
                  autoFocus
                  required
                  maxLength={200}
                  placeholder="Введите логин"
                />
              </label>
              <label>
                Пароль
                <input
                  name="password"
                  type="password"
                  autoComplete="current-password"
                  required
                  maxLength={128}
                  placeholder="Введите пароль"
                />
              </label>
            </fieldset>
            {error && <ErrorNotice message={error} />}
            <button
              className="button primary full login-submit"
              disabled={pending}
            >
              {pending ? (
                <>
                  <LoaderCircle size={18} className="spin" />
                  Входим…
                </>
              ) : (
                <>
                  Войти в систему
                  <ArrowRight size={18} />
                </>
              )}
            </button>
          </form>
          <p className="login-help">
            Доступ предоставляется администратором.
            <br />
            Самостоятельная регистрация не предусмотрена.
          </p>
        </div>
        <div className="login-bottom">
          <ShieldCheck size={15} />
          Централизованный контроль TLS-сертификатов
        </div>
      </section>
    </main>
  );
}

export default function App() {
  const [user, setUser] = useState<string | null>(null);
  const [booting, setBooting] = useState(true);
  const [sessionNotice, setSessionNotice] = useState("");
  const [route, setRoute] = useState(
    window.location.hash.slice(1) || "/overview",
  );
  const [revision, setRevision] = useState(0);
  const [adding, setAdding] = useState(false);
  const [toast, setToast] = useState("");
  const [logoutPending, setLogoutPending] = useState(false);
  const [logoutError, setLogoutError] = useState("");
  const [bootError, setBootError] = useState("");
  async function bootstrap() {
    setBooting(true);
    setBootError("");
    try {
      setUser(
        (
          await request<{ username: string }>(
            "/auth/me",
            "GET",
            undefined,
            false,
          )
        ).username,
      );
    } catch (error) {
      if (
        !("status" in (error as object)) ||
        (error as { status: number }).status !== 401
      )
        setBootError((error as Error).message);
    } finally {
      setBooting(false);
    }
  }
  useEffect(() => {
    bootstrap();
    const change = () => setRoute(window.location.hash.slice(1) || "/overview");
    window.addEventListener("hashchange", change);
    return () => window.removeEventListener("hashchange", change);
  }, []);
  useEffect(() => {
    const expired = () => {
      setUser(null);
      setAdding(false);
      setSessionNotice("Сессия завершена. Войдите снова, чтобы продолжить.");
    };
    window.addEventListener("session-expired", expired);
    return () => window.removeEventListener("session-expired", expired);
  }, []);
  useEffect(() => {
    if (!toast) return;
    const timer = setTimeout(() => setToast(""), 6500);
    return () => clearTimeout(timer);
  }, [toast]);
  // Refresh observed data in an open browser without initiating network TLS probes.
  useEffect(() => {
    if (!user) return;
    const timer = setInterval(() => {
      if (!document.hidden) setRevision((v) => v + 1);
    }, 60_000);
    return () => clearInterval(timer);
  }, [user]);
  function changed(message: string) {
    setRevision((value) => value + 1);
    setToast(message);
  }
  async function logout() {
    setLogoutPending(true);
    setLogoutError("");
    try {
      await request("/auth/logout", "POST");
      setUser(null);
      setSessionNotice("");
    } catch (error) {
      setLogoutError((error as Error).message);
    } finally {
      setLogoutPending(false);
    }
  }
  if (booting)
    return (
      <main className="boot">
        <Brand />
        <Busy>Открываем рабочее пространство…</Busy>
      </main>
    );
  if (bootError)
    return (
      <main className="boot">
        <Brand />
        <ErrorNotice message={bootError} retry={bootstrap} />
      </main>
    );
  if (!user)
    return (
      <Login
        notice={sessionNotice}
        onLogin={(name) => {
          setUser(name);
          setSessionNotice("");
          setRevision((v) => v + 1);
        }}
      />
    );
  const detailMatch = route.match(/^\/services\/(\d+)$/);
  const registry = route === "/services";
  const overview = route === "/overview" || route === "/";
  return (
    <div className="app-shell">
      <aside className="sidebar">
        <a
          className="brand-link"
          href="#/overview"
          aria-label="CertWatch — обзор"
        >
          <Brand />
        </a>
        <span className="nav-caption">РАБОЧЕЕ ПРОСТРАНСТВО</span>
        <nav aria-label="Основная навигация">
          <a
            href="#/overview"
            className={overview ? "active" : ""}
            aria-current={overview ? "page" : undefined}
          >
            <LayoutDashboard size={19} />
            <span>Обзор</span>
          </a>
          <a
            href="#/services"
            className={registry || detailMatch ? "active" : ""}
            aria-current={registry || detailMatch ? "page" : undefined}
          >
            <Server size={19} />
            <span>Сервисы</span>
          </a>
        </nav>
        <div className="sidebar-bottom">
          <div className="sidebar-note">
            <span className="sidebar-note-icon">
              <ShieldCheck size={20} />
            </span>
            <strong>Время имеет значение</strong>
            <p>
              Предупреждение за 30 дней.
              <br />
              Критический срок — 7 дней.
            </p>
          </div>
          <div className="sidebar-version">
            CERTWATCH <span>MVP · 01</span>
          </div>
        </div>
      </aside>
      <div className="workspace">
        <header className="topbar">
          <span>
            Рабочее пространство <span className="breadcrumb-divider">/</span>{" "}
            <strong>{overview ? "Обзор" : "Сервисы"}</strong>
          </span>
          <div className="account">
            <span className="avatar">{user.slice(0, 1).toUpperCase()}</span>
            <span>
              {user}
              <small>Администратор</small>
            </span>
            <button
              className="icon-button"
              onClick={logout}
              disabled={logoutPending}
              aria-label="Выйти из системы"
            >
              <LogOut size={18} />
            </button>
          </div>
        </header>
        <main className="page-content">
          {logoutError && <ErrorNotice message={logoutError} />}{" "}
          {overview ? (
            <Overview revision={revision} onAdd={() => setAdding(true)} />
          ) : registry ? (
            <Registry revision={revision} onAdd={() => setAdding(true)} />
          ) : detailMatch ? (
            <ServiceDetail
              key={detailMatch[1]}
              id={Number(detailMatch[1])}
              revision={revision}
              onChanged={changed}
            />
          ) : (
            <div className="panel not-found">
              <h1>Страница не найдена</h1>
              <a className="button primary" href="#/overview">
                Вернуться к обзору
              </a>
            </div>
          )}
          <footer className="page-footer">
            <span>CertWatch</span>
            <span>Мониторинг и управление жизненным циклом TLS</span>
          </footer>
        </main>
      </div>
      {adding && (
        <ServiceForm
          onClose={() => setAdding(false)}
          onSaved={(result) => {
            setAdding(false);
            window.location.hash = `/services/${result.service.id}`;
            changed(
              result.warning
                ? "Сервис сохранён, но первая проверка не сохранилась. Запустите её повторно."
                : "Сервис добавлен. Первая проверка завершена.",
            );
          }}
        />
      )}{" "}
      {toast && (
        <div className="toast" role="status">
          <Check size={18} />
          <span>{toast}</span>
          <button
            className="icon-button"
            onClick={() => setToast("")}
            aria-label="Скрыть уведомление"
          >
            <X size={17} />
          </button>
        </div>
      )}
    </div>
  );
}
