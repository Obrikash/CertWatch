import { useEffect, useState, type FormEvent } from "react";
import {
  Activity,
  Archive,
  ArrowLeft,
  ArrowRight,
  ArrowUpRight,
  CalendarClock,
  Check,
  CircleAlert,
  Clock3,
  FileKey2,
  LoaderCircle,
  Pencil,
  Plus,
  RefreshCw,
  Search,
  Server,
  ShieldCheck,
  TriangleAlert,
} from "lucide-react";
import { request } from "./api";
import {
  Busy,
  CheckBadge,
  Dialog,
  Empty,
  ErrorNotice,
  ServiceForm,
  ServiceTable,
  Status,
} from "./components";
import {
  checkLabels,
  date,
  endpoint,
  eventLabels,
  remaining,
  validity,
} from "./format";
import type {
  Certificate,
  Check as CheckResult,
  Dashboard,
  HistoryPage,
  LifecycleEvent,
  Service,
  ServicePage,
  ServiceResponse,
  Validity,
} from "./types";
import { useRemote } from "./useRemote";

type PageProps = { revision: number; onAdd: () => void };
const validityOrder: Validity[] = [
  "valid",
  "expiring",
  "critical",
  "expired",
  "not_yet_valid",
  "unknown",
];

export function Overview({ revision, onAdd }: PageProps) {
  const { data, error, loading, reload } = useRemote(
    () =>
      Promise.all([
        request<Dashboard>("/dashboard"),
        request<ServicePage>("/services?limit=100"),
      ]),
    [revision],
  );
  if (!data)
    return error ? <ErrorNotice message={error} retry={reload} /> : <Busy />;
  const [summary, services] = data;
  const weights: Record<Validity, number> = {
    expired: 0,
    critical: 1,
    not_yet_valid: 2,
    unknown: 3,
    expiring: 4,
    valid: 5,
  };
  const attention = services.items
    .filter((s) => s.validity !== "valid" || s.check_status === "error")
    .sort((a, b) => {
      const rank = (s: Service) =>
        s.check_status === "error"
          ? Math.min(2, weights[s.validity])
          : weights[s.validity];
      return rank(a) - rank(b);
    })
    .slice(0, 5);
  let edge = 0;
  const gradient = validityOrder
    .map((key) => {
      const start = edge;
      edge += (summary.by_validity[key] / (summary.total_services || 1)) * 100;
      return `${validity[key].color} ${start}% ${edge}%`;
    })
    .join(", ");
  return (
    <>
      <div className="page-heading">
        <div>
          <div className="eyebrow">ОБЗОР ИНФРАСТРУКТУРЫ</div>
          <h1>
            Сертификаты под контролем<span className="accent">.</span>
          </h1>
          <p>Сроки действия, проверки и работа по замене — в одном месте.</p>
        </div>
        <button className="button primary" onClick={onAdd}>
          <Plus size={17} />
          Добавить сервис
        </button>
      </div>
      {error && <ErrorNotice message={error} retry={reload} />}
      <div className="stats" aria-busy={loading}>
        {[
          {
            title: "Сервисов на контроле",
            number: summary.total_services,
            icon: Server,
            caption: "Активные сервисы",
            tone: "",
          },
          {
            title: "Истекают в течение 30 дней",
            number: summary.by_validity.expiring + summary.by_validity.critical,
            icon: CalendarClock,
            caption: `Из них критических: ${summary.by_validity.critical}`,
            tone: "amber",
          },
          {
            title: "Срок действия истёк",
            number: summary.by_validity.expired,
            icon: CircleAlert,
            caption: "Требуют замены сертификата",
            tone: "red",
          },
          {
            title: "Ошибки подключения",
            number: summary.by_check_status.error,
            icon: Activity,
            caption: "Результат последней проверки",
            tone: "blue",
          },
        ].map((stat) => (
          <div className={`stat ${stat.tone}`} key={stat.title}>
            <div className="stat-heading">
              <span>{stat.title}</span>
              <stat.icon size={18} />
            </div>
            <strong>{stat.number.toString().padStart(2, "0")}</strong>
            <small>{stat.caption}</small>
          </div>
        ))}
      </div>
      <div className="overview-grid">
        <section className="panel distribution">
          <div className="panel-heading">
            <div>
              <h2>Срок действия</h2>
              <p>Состояние полученных сертификатов</p>
            </div>
            <ShieldCheck size={19} className="muted" />
          </div>
          <div className="distribution-body">
            <div
              className="donut"
              style={{
                background: summary.total_services
                  ? `conic-gradient(${gradient})`
                  : "#eceee9",
              }}
              role="img"
              aria-label={`Действуют без предупреждений: ${summary.by_validity.valid} из ${summary.total_services}`}
            >
              <div>
                <strong>
                  {summary.total_services
                    ? Math.round(
                        (summary.by_validity.valid / summary.total_services) *
                          100,
                      )
                    : 0}
                  <span>%</span>
                </strong>
                <small>без предупреждений</small>
              </div>
            </div>
            <div className="legend">
              {validityOrder.map((key) => (
                <div key={key}>
                  <span>
                    <i style={{ background: validity[key].color }} />
                    {validity[key].label}
                  </span>
                  <strong>{summary.by_validity[key]}</strong>
                </div>
              ))}
            </div>
          </div>
          <div className="panel-footnote">
            Состояние срока не означает проверку доверия сертификату.
          </div>
        </section>
        <section className="panel workflow-panel">
          <div className="panel-heading">
            <div>
              <h2>Работа по замене</h2>
              <p>От отметки до нового сертификата</p>
            </div>
            <FileKey2 size={19} className="muted" />
          </div>
          <div className="workflow-count">
            <strong>{summary.renewal_in_progress}</strong>
            <span>
              сервисов
              <br />с заменой в работе
            </span>
          </div>
          <ol className="workflow-steps">
            <li>
              <span>01</span>Отметьте начало замены в карточке
            </li>
            <li>
              <span>02</span>Установите новый сертификат на сервисе
            </li>
            <li>
              <span>03</span>Проверка обнаружит новый отпечаток
            </li>
          </ol>
          <a className="text-link" href="#/services">
            Открыть реестр <ArrowUpRight size={16} />
          </a>
        </section>
      </div>
      <section className="panel">
        <div className="panel-heading">
          <div>
            <h2>
              Требуют внимания{" "}
              <span className="count-label">{attention.length}</span>
            </h2>
            <p>Сначала критические сроки и ошибки</p>
          </div>
          <button
            className="icon-button"
            aria-label="Обновить обзор"
            onClick={reload}
            disabled={loading}
          >
            <RefreshCw size={17} className={loading ? "spin" : ""} />
          </button>
        </div>
        {!summary.total_services ? (
          <Empty
            title="Начните с первого сервиса"
            description="Добавьте домен или IP, чтобы увидеть сертификат, срок действия и историю проверок."
            action={onAdd}
          />
        ) : !attention.length ? (
          <div className="all-clear">
            <span>
              <Check size={24} />
            </span>
            <div>
              <h3>Всё спокойно</h3>
              <p>
                У активных сервисов нет предупреждений по сроку или ошибок
                последней проверки.
              </p>
            </div>
          </div>
        ) : (
          <ServiceTable items={attention} compact />
        )}
        <a className="panel-bottom-link" href="#/services">
          Все сервисы <ArrowRight size={15} />
        </a>
      </section>
    </>
  );
}

export function Registry({ revision, onAdd }: PageProps) {
  const [search, setSearch] = useState("");
  const [debounced, setDebounced] = useState("");
  const [state, setState] = useState("");
  const [check, setCheck] = useState("");
  const [archived, setArchived] = useState(false);
  const [offset, setOffset] = useState(0);
  useEffect(() => {
    const timer = setTimeout(() => {
      setDebounced(search.trim());
      setOffset(0);
    }, 250);
    return () => clearTimeout(timer);
  }, [search]);
  const query = new URLSearchParams({
    q: debounced,
    validity: state,
    check_status: check,
    archived: String(archived),
    limit: "10",
    offset: String(offset),
  });
  const { data, error, loading, reload } = useRemote(
    () => request<ServicePage>(`/services?${query}`),
    [revision, debounced, state, check, archived, offset],
  );
  return (
    <>
      <div className="page-heading">
        <div>
          <div className="eyebrow">РЕЕСТР СЕРВИСОВ</div>
          <h1>
            Вся инфраструктура<span className="accent">.</span>
          </h1>
          <p>Адреса, сертификаты и ответственные за каждый сервис.</p>
        </div>
        <button className="button primary" onClick={onAdd}>
          <Plus size={17} />
          Добавить сервис
        </button>
      </div>
      <section className="panel registry">
        <div className="registry-tabs" role="group" aria-label="Учёт сервисов">
          <button
            className={!archived ? "selected" : ""}
            onClick={() => {
              setArchived(false);
              setOffset(0);
            }}
            aria-pressed={!archived}
          >
            Активные сервисы
          </button>
          <button
            className={archived ? "selected" : ""}
            onClick={() => {
              setArchived(true);
              setOffset(0);
            }}
            aria-pressed={archived}
          >
            <Archive size={15} />
            Архив
          </button>
        </div>
        <div className="filters">
          <label className="search-input">
            <Search size={18} />
            <input
              aria-label="Поиск по названию или домену"
              placeholder="Найти сервис или домен…"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              maxLength={253}
            />
          </label>
          <label className="sr-only" htmlFor="validity-filter">
            Срок сертификата
          </label>
          <select
            id="validity-filter"
            value={state}
            onChange={(e) => {
              setState(e.target.value);
              setOffset(0);
            }}
          >
            <option value="">Все сроки</option>
            {validityOrder.map((value) => (
              <option key={value} value={value}>
                {validity[value].label}
              </option>
            ))}
          </select>
          <label className="sr-only" htmlFor="check-filter">
            Результат проверки
          </label>
          <select
            id="check-filter"
            value={check}
            onChange={(e) => {
              setCheck(e.target.value);
              setOffset(0);
            }}
          >
            <option value="">Все проверки</option>
            <option value="success">Сертификат получен</option>
            <option value="error">Ошибка подключения</option>
            <option value="never_checked">Не проверен</option>
          </select>
          <button
            className="icon-button"
            onClick={reload}
            disabled={loading}
            aria-label="Обновить реестр"
          >
            <RefreshCw size={17} className={loading ? "spin" : ""} />
          </button>
        </div>
        {error && <ErrorNotice message={error} retry={reload} />}
        <div
          aria-busy={loading}
          className={loading && data ? "refreshing" : ""}
        >
          {!data ? (
            loading && <Busy />
          ) : data.items.length ? (
            <ServiceTable items={data.items} />
          ) : (
            <Empty
              title={
                archived
                  ? "Архив пуст"
                  : search || state || check
                    ? "Ничего не найдено"
                    : "Пока нет сервисов"
              }
              description={
                archived
                  ? "Здесь появятся сервисы, снятые с мониторинга."
                  : search || state || check
                    ? "Измените поисковый запрос или фильтры."
                    : "Добавьте первый сервис и начните следить за его сертификатом."
              }
              action={
                !archived && !search && !state && !check ? onAdd : undefined
              }
            />
          )}
        </div>
        {data && (
          <div className="pagination">
            <span>
              {data.total
                ? `${offset + 1}–${Math.min(offset + 10, data.total)} из ${data.total}`
                : "0 сервисов"}
            </span>
            <div>
              <button
                className="button small secondary"
                disabled={!offset || loading}
                onClick={() => setOffset((value) => Math.max(0, value - 10))}
              >
                Назад
              </button>
              <button
                className="button small secondary"
                disabled={offset + 10 >= data.total || loading}
                onClick={() => setOffset((value) => value + 10)}
              >
                Далее
              </button>
            </div>
          </div>
        )}
      </section>
      <p className="page-footnote">
        <Clock3 size={14} />
        Активные сервисы проверяются автоматически. Время отображается в часовом
        поясе вашего браузера.
      </p>
    </>
  );
}

export function ServiceDetail({
  id,
  revision,
  onChanged,
}: {
  id: number;
  revision: number;
  onChanged: (message: string) => void;
}) {
  const { data, error, loading, reload } = useRemote(
    () => request<ServiceResponse>(`/services/${id}`),
    [id, revision],
  );
  const [action, setAction] = useState<"edit" | "renew" | "archive" | null>(
    null,
  );
  const [checking, setChecking] = useState(false);
  const [actionError, setActionError] = useState("");
  if (!data)
    return error ? <ErrorNotice message={error} retry={reload} /> : <Busy />;
  const s = data.service;
  const cert = s.current_certificate;
  async function checkNow() {
    setChecking(true);
    setActionError("");
    try {
      const result = await request<ServiceResponse>(
        `/services/${id}/check`,
        "POST",
      );
      onChanged(
        result.service.check_status === "error"
          ? "Проверка завершена с ошибкой подключения. Результат сохранён."
          : "Сертификат проверен. Данные обновлены.",
      );
    } catch (error) {
      setActionError((error as Error).message);
    } finally {
      setChecking(false);
    }
  }
  return (
    <>
      <a className="back-link" href="#/services">
        <ArrowLeft size={15} />
        Реестр сервисов
      </a>
      <div className="page-heading detail-heading">
        <div>
          <div className="eyebrow">КАРТОЧКА СЕРВИСА · #{s.id}</div>
          <h1>{s.name}</h1>
          <p className="mono">{endpoint(s)}</p>
        </div>
        {!s.archived_at && (
          <div className="button-row">
            <button
              className="button secondary"
              onClick={() => setAction("edit")}
              disabled={checking}
            >
              <Pencil size={16} />
              Изменить
            </button>
            <button
              className="button primary"
              onClick={checkNow}
              disabled={checking}
            >
              {checking ? (
                <LoaderCircle className="spin" size={16} />
              ) : (
                <RefreshCw size={16} />
              )}{" "}
              {checking ? "Проверяем…" : "Проверить сейчас"}
            </button>
          </div>
        )}
      </div>
      {error && <ErrorNotice message={error} retry={reload} />}{" "}
      {actionError && <ErrorNotice message={actionError} />}
      {s.archived_at && (
        <div className="archive-notice">
          <Archive size={19} />
          <div>
            <strong>Сервис в архиве</strong>
            <p>
              Мониторинг остановлен {date(s.archived_at, true)}. Сертификаты и
              история сохранены.
            </p>
          </div>
        </div>
      )}
      {s.check_status === "error" && (
        <div className="connection-notice">
          <TriangleAlert size={20} />
          <div>
            <strong>Последняя проверка не удалась</strong>
            <p>{s.last_check?.error}</p>
            {cert && (
              <small>
                Показан последний полученный сертификат от{" "}
                {date(s.last_success_at, true)}. Его срок оценивается отдельно.
              </small>
            )}
          </div>
        </div>
      )}
      <div className="detail-stats" aria-busy={loading}>
        <section className="panel">
          <span className="eyebrow">СРОК СЕРТИФИКАТА</span>
          <Status service={s} />
          <p>{remaining(s)}</p>
        </section>
        <section className="panel">
          <span className="eyebrow">ПОСЛЕДНЯЯ ПРОВЕРКА</span>
          <CheckBadge service={s} />
          <p>
            {s.last_check
              ? date(s.last_check.checked_at, true)
              : "Проверок пока нет"}
          </p>
        </section>
        <section className="panel">
          <span className="eyebrow">РАБОТА ПО ЗАМЕНЕ</span>
          <strong className={s.renewal_in_progress ? "text-amber" : ""}>
            {s.renewal_in_progress ? "В работе" : "Не начата"}
          </strong>
          <p>
            {s.renewal_note ||
              "При смене отпечатка отметка снимается автоматически."}
          </p>
        </section>
      </div>
      <div className="detail-grid">
        <section className="panel certificate-panel">
          <div className="panel-heading">
            <div>
              <h2>Текущий сертификат</h2>
              <p>Открытые данные X.509</p>
            </div>
            <FileKey2 size={20} className="muted" />
          </div>
          {cert ? (
            <>
              <dl className="certificate-fields">
                <div>
                  <dt>Субъект</dt>
                  <dd>{cert.subject || "Не указан"}</dd>
                </div>
                <div>
                  <dt>Издатель</dt>
                  <dd>{cert.issuer || "Не указан"}</dd>
                </div>
                <div className="date-pair">
                  <div>
                    <dt>Начало действия</dt>
                    <dd>{date(cert.not_before, true)}</dd>
                  </div>
                  <div>
                    <dt>Окончание действия</dt>
                    <dd>{date(cert.not_after, true)}</dd>
                  </div>
                </div>
                <div>
                  <dt>Доменные имена и IP</dt>
                  <dd className="domain-tags">
                    {[...cert.dns_names, ...cert.ip_addresses].length
                      ? [...cert.dns_names, ...cert.ip_addresses].map(
                          (name, i) => (
                            <span className="mono" key={`${name}-${i}`}>
                              {name}
                            </span>
                          ),
                        )
                      : "Не указаны"}
                  </dd>
                </div>
                <div>
                  <dt>Серийный номер</dt>
                  <dd className="mono">{cert.serial_number}</dd>
                </div>
                <div>
                  <dt>Отпечаток SHA-256</dt>
                  <dd className="mono fingerprint">
                    {cert.fingerprint_sha256}
                  </dd>
                </div>
                <div>
                  <dt>Впервые обнаружен</dt>
                  <dd>{date(cert.first_seen_at, true)}</dd>
                </div>
              </dl>
              <div className="panel-footnote">
                Проверяются сроки действия. Цепочка доверия, соответствие домену
                и отзыв не проверяются.
              </div>
            </>
          ) : (
            <Empty
              title="Сертификат не получен"
              description="Проверьте адрес, порт и доступность TLS-сервиса. Ошибка подключения не означает истечение сертификата."
            />
          )}
        </section>
        <aside className="service-aside">
          <section className="panel">
            <div className="panel-heading">
              <h2>О сервисе</h2>
              <Server size={18} className="muted" />
            </div>
            <dl className="certificate-fields">
              <div>
                <dt>Ответственный</dt>
                <dd>{s.owner || "Не назначен"}</dd>
              </div>
              <div>
                <dt>Примечание</dt>
                <dd className="preserve-lines">
                  {s.notes || "Нет примечания"}
                </dd>
              </div>
              <div>
                <dt>Добавлен</dt>
                <dd>{date(s.created_at, true)}</dd>
              </div>
              <div>
                <dt>Последнее успешное получение</dt>
                <dd>{date(s.last_success_at, true)}</dd>
              </div>
            </dl>
          </section>
          {!s.archived_at && (
            <section className="panel lifecycle-card">
              <div className="lifecycle-icon">
                <CalendarClock size={23} />
              </div>
              <h3>
                {s.renewal_in_progress
                  ? "Замена уже в работе"
                  : "Планируете замену?"}
              </h3>
              <p>
                Отметьте работу и оставьте заметку. Следующая проверка обнаружит
                новый сертификат и сохранит предыдущий в истории.
              </p>
              <button
                className="button secondary full"
                onClick={() => setAction("renew")}
              >
                {s.renewal_in_progress ? "Изменить заметку" : "Начать замену"}
              </button>
              <button
                className="archive-button"
                onClick={() => setAction("archive")}
              >
                <Archive size={15} />
                Архивировать сервис
              </button>
            </section>
          )}
        </aside>
      </div>
      <History id={id} revision={revision} />
      {action === "edit" && (
        <ServiceForm
          service={s}
          onClose={() => setAction(null)}
          onSaved={() => {
            setAction(null);
            onChanged("Данные сервиса сохранены.");
          }}
        />
      )}{" "}
      {action && action !== "edit" && (
        <LifecycleDialog
          service={s}
          action={action}
          onClose={() => setAction(null)}
          onSaved={() => {
            const kind = action;
            setAction(null);
            onChanged(
              kind === "archive"
                ? "Сервис архивирован. Мониторинг остановлен."
                : "Заметка о замене сохранена.",
            );
          }}
        />
      )}{" "}
    </>
  );
}

function LifecycleDialog({
  service,
  action,
  onClose,
  onSaved,
}: {
  service: Service;
  action: "renew" | "archive";
  onClose: () => void;
  onSaved: () => void;
}) {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const note = String(new FormData(e.currentTarget).get("note") ?? "").trim();
    setPending(true);
    setError("");
    try {
      await request(
        `/services/${service.id}/${action === "renew" ? "renewal" : "archive"}`,
        action === "renew" ? "PUT" : "POST",
        action === "renew" ? { note } : undefined,
      );
      onSaved();
    } catch (error) {
      setError((error as Error).message);
    } finally {
      setPending(false);
    }
  }
  return (
    <Dialog
      title={
        action === "renew"
          ? service.renewal_in_progress
            ? "Заметка о замене"
            : "Начать работу по замене"
          : "Архивировать сервис?"
      }
      busy={pending}
      onClose={onClose}
    >
      <form onSubmit={submit}>
        {action === "renew" ? (
          <>
            <p className="dialog-intro">
              Замена и установка сертификата выполняются на самом сервисе. Здесь
              сохраняется ход работы.
            </p>
            <label>
              Примечание
              <textarea
                autoFocus
                name="note"
                maxLength={4000}
                rows={4}
                defaultValue={service.renewal_note}
                placeholder="Например, номер задачи и планируемая дата"
                disabled={pending}
              />
            </label>
          </>
        ) : (
          <p className="dialog-intro">
            Мониторинг «{service.name}» остановится. История сохранится в
            архиве; вернуть сервис в активный реестр в этой версии нельзя.
          </p>
        )}
        {error && <ErrorNotice message={error} />}
        <div className="dialog-actions">
          <button
            className="button secondary"
            type="button"
            onClick={onClose}
            disabled={pending}
          >
            Отмена
          </button>
          <button
            className={`button ${action === "archive" ? "danger" : "primary"}`}
            disabled={pending}
          >
            {pending && <LoaderCircle size={16} className="spin" />}
            {action === "archive" ? "Архивировать" : "Сохранить"}
          </button>
        </div>
      </form>
    </Dialog>
  );
}

function History({ id, revision }: { id: number; revision: number }) {
  const [tab, setTab] = useState<"checks" | "certificates" | "events">(
    "checks",
  );
  const [offset, setOffset] = useState(0);
  const { data, error, loading, reload } = useRemote(
    () =>
      request<HistoryPage<CheckResult | Certificate | LifecycleEvent>>(
        `/services/${id}/${tab}?limit=10&offset=${offset}`,
      ),
    [id, revision, tab, offset],
  );
  return (
    <section className="panel history-panel">
      <div className="panel-heading">
        <div>
          <h2>История сервиса</h2>
          <p>Результаты наблюдения и действия администратора</p>
        </div>
        <Clock3 size={19} className="muted" />
      </div>
      <div className="history-tabs" role="group" aria-label="Тип истории">
        {(
          [
            ["checks", "Проверки"],
            ["certificates", "Сертификаты"],
            ["events", "События"],
          ] as const
        ).map(([value, name]) => (
          <button
            key={value}
            aria-pressed={tab === value}
            className={tab === value ? "selected" : ""}
            onClick={() => {
              setTab(value);
              setOffset(0);
            }}
          >
            {name}
          </button>
        ))}
      </div>
      {error && <ErrorNotice message={error} retry={reload} />}
      <div className={loading ? "refreshing" : ""} aria-busy={loading}>
        {!data ? (
          <Busy />
        ) : !data.items.length ? (
          <div className="history-empty">Записей пока нет.</div>
        ) : (
          <div className="history-list">
            {data.items.map((item) => (
              <HistoryItem key={item.id} item={item} />
            ))}
          </div>
        )}
      </div>
      {data && (
        <div className="pagination">
          <span>
            Записи{" "}
            {data.items.length
              ? `${offset + 1}–${offset + data.items.length}`
              : "отсутствуют"}
          </span>
          <div>
            <button
              className="button small secondary"
              disabled={!offset || loading}
              onClick={() => setOffset((v) => Math.max(0, v - 10))}
            >
              Назад
            </button>
            <button
              className="button small secondary"
              disabled={!data.has_more || loading}
              onClick={() => setOffset((v) => v + 10)}
            >
              Далее
            </button>
          </div>
        </div>
      )}
    </section>
  );
}

function HistoryItem({
  item,
}: {
  item: CheckResult | Certificate | LifecycleEvent;
}) {
  if ("success" in item)
    return (
      <article className="history-item">
        <span className={`history-icon ${item.success ? "green" : "red"}`}>
          {item.success ? <Check size={17} /> : <TriangleAlert size={17} />}
        </span>
        <div>
          <strong>
            {item.success
              ? "Сертификат получен"
              : "Ошибка получения сертификата"}
          </strong>
          <p>{item.error || `Версия сертификата #${item.certificate_id}`}</p>
          <small>
            {
              {
                initial: "При добавлении",
                manual: "Ручная проверка",
                scheduled: "По расписанию",
              }[item.source]
            }
          </small>
        </div>
        <time>{date(item.checked_at, true)}</time>
      </article>
    );
  if ("fingerprint_sha256" in item)
    return (
      <article className="history-item">
        <span className="history-icon gray">
          <FileKey2 size={18} />
        </span>
        <div>
          <strong>Сертификат #{item.id}</strong>
          <p>{item.issuer || "Издатель не указан"}</p>
          <small>
            Действует с {date(item.not_before)} до {date(item.not_after)}
          </small>
          <p className="mono fingerprint">{item.fingerprint_sha256}</p>
        </div>
        <time>{date(item.first_seen_at, true)}</time>
      </article>
    );
  return (
    <article className="history-item">
      <span className="history-icon gray">
        <Activity size={17} />
      </span>
      <div>
        <strong>{eventLabels[item.kind] ?? item.kind}</strong>
        {item.note && <p className="preserve-lines">{item.note}</p>}
        {item.certificate_id && (
          <small>
            {item.previous_certificate_id
              ? `Сертификат #${item.previous_certificate_id} → #${item.certificate_id}`
              : `Сертификат #${item.certificate_id}`}
          </small>
        )}
      </div>
      <time>{date(item.created_at, true)}</time>
    </article>
  );
}
