import {
  useEffect,
  useId,
  useRef,
  useState,
  type FormEvent,
  type ReactNode,
} from "react";
import {
  ArrowRight,
  Check,
  LoaderCircle,
  Plus,
  Server,
  ShieldCheck,
  TriangleAlert,
  X,
} from "lucide-react";
import { request } from "./api";
import { checkLabels, date, endpoint, remaining, validity } from "./format";
import type { Service, ServiceResponse } from "./types";

export function Brand() {
  return (
    <div className="brand">
      <span className="brand-mark">
        <ShieldCheck size={25} />
      </span>
      <span>
        CertWatch<small>Управление TLS</small>
      </span>
    </div>
  );
}
export function Status({ service }: { service: Service }) {
  return (
    <span className={`badge ${validity[service.validity].tone}`}>
      <i />
      {validity[service.validity].label}
    </span>
  );
}
export function CheckBadge({ service }: { service: Service }) {
  return (
    <span
      className={`check-state ${service.check_status === "error" ? "text-red" : ""}`}
    >
      {service.check_status === "success" ? (
        <Check size={14} />
      ) : service.check_status === "error" ? (
        <TriangleAlert size={14} />
      ) : (
        <span className="tiny-dot" />
      )}
      {checkLabels[service.check_status]}
    </span>
  );
}
export function Busy({
  children = "Загрузка данных…",
}: {
  children?: ReactNode;
}) {
  return (
    <div className="loading" role="status">
      <LoaderCircle className="spin" size={20} />
      {children}
    </div>
  );
}
export function ErrorNotice({
  message,
  retry,
}: {
  message: string;
  retry?: () => void;
}) {
  return (
    <div className="error-notice" role="alert">
      <TriangleAlert size={18} />
      <span>{message}</span>
      {retry && (
        <button className="text-button" onClick={retry}>
          Повторить
        </button>
      )}
    </div>
  );
}
export function Empty({
  title,
  description,
  action,
}: {
  title: string;
  description: string;
  action?: () => void;
}) {
  return (
    <div className="empty">
      <div className="empty-symbol">
        <Server size={26} />
      </div>
      <h3>{title}</h3>
      <p>{description}</p>
      {action && (
        <button className="button primary" onClick={action}>
          <Plus size={17} />
          Добавить сервис
        </button>
      )}
    </div>
  );
}
export function ServiceTable({
  items,
  compact = false,
}: {
  items: Service[];
  compact?: boolean;
}) {
  return (
    <div className="table-scroll">
      <table className="service-table">
        <thead>
          <tr>
            <th>Сервис</th>
            <th>Срок сертификата</th>
            {!compact && <th>Ответственный</th>}
            <th>Последняя проверка</th>
            <th>
              <span className="sr-only">Открыть</span>
            </th>
          </tr>
        </thead>
        <tbody>
          {items.map((s) => (
            <tr key={s.id}>
              <td>
                <a className="service-link" href={`#/services/${s.id}`}>
                  <span className="service-icon">
                    <Server size={17} />
                  </span>
                  <span>
                    <strong>{s.name}</strong>
                    <small className="mono">{endpoint(s)}</small>
                  </span>
                </a>
                {s.renewal_in_progress && (
                  <span className="renewal-tag">Замена в работе</span>
                )}
              </td>
              <td>
                <Status service={s} />
                <small className="subline">{remaining(s)}</small>
              </td>
              {!compact && (
                <td>{s.owner || <span className="muted">Не назначен</span>}</td>
              )}
              <td>
                <CheckBadge service={s} />
                <small className="subline">
                  {s.last_check
                    ? date(s.last_check.checked_at, true)
                    : "Ожидает проверки"}
                </small>
              </td>
              <td>
                <a
                  className="icon-button"
                  href={`#/services/${s.id}`}
                  aria-label={`Открыть ${s.name}`}
                >
                  <ArrowRight size={17} />
                </a>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
export function Dialog({
  title,
  children,
  onClose,
  busy = false,
}: {
  title: string;
  children: ReactNode;
  onClose: () => void;
  busy?: boolean;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  useEffect(() => {
    const element = ref.current!;
    element.showModal();
    return () => element.close();
  }, []);
  return (
    <dialog
      ref={ref}
      aria-labelledby={titleId}
      onCancel={(e) => {
        e.preventDefault();
        if (!busy) onClose();
      }}
      onClick={(e) => {
        if (e.target === e.currentTarget && !busy) onClose();
      }}
    >
      <div className="dialog-body">
        <div className="dialog-heading">
          <h2 id={titleId}>{title}</h2>
          <button
            className="icon-button"
            aria-label="Закрыть"
            disabled={busy}
            onClick={onClose}
          >
            <X size={20} />
          </button>
        </div>
        {children}
      </div>
    </dialog>
  );
}
export function ServiceForm({
  service,
  onClose,
  onSaved,
}: {
  service?: Service;
  onClose: () => void;
  onSaved: (value: ServiceResponse) => void;
}) {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    setPending(true);
    setError("");
    try {
      const fields = {
        name: String(form.get("name")).trim(),
        owner: String(form.get("owner")).trim(),
        notes: String(form.get("notes")).trim(),
      };
      const value = service
        ? await request<ServiceResponse>(
            `/services/${service.id}`,
            "PATCH",
            fields,
          )
        : await request<ServiceResponse>("/services", "POST", {
            ...fields,
            host: String(form.get("host")).trim(),
            port: Number(form.get("port")),
          });
      onSaved(value);
    } catch (error) {
      setError((error as Error).message);
    } finally {
      setPending(false);
    }
  }
  return (
    <Dialog
      title={service ? "Изменить сервис" : "Новый сервис"}
      onClose={onClose}
      busy={pending}
    >
      <p className="dialog-intro">
        {service
          ? "Адрес сервиса закреплён за его историей. Для другого адреса добавьте новый сервис."
          : "Добавьте сервис, который вы вправе проверять. Мы сразу получим его TLS-сертификат."}
      </p>
      <form onSubmit={submit}>
        <fieldset disabled={pending}>
          <label>
            Название
            <input
              autoFocus
              name="name"
              required
              maxLength={200}
              defaultValue={service?.name}
              placeholder="Например, основной сайт"
            />
          </label>
          {!service && (
            <div className="form-grid host-grid">
              <label>
                Домен или IP
                <input
                  name="host"
                  required
                  maxLength={253}
                  placeholder="example.org"
                  autoCapitalize="none"
                  spellCheck={false}
                />
                <small>Без https://, пути и порта</small>
              </label>
              <label>
                TLS-порт
                <input
                  name="port"
                  type="number"
                  required
                  min={1}
                  max={65535}
                  defaultValue={443}
                />
              </label>
            </div>
          )}
          <label>
            Ответственный <span className="optional">необязательно</span>
            <input
              name="owner"
              maxLength={200}
              defaultValue={service?.owner}
              placeholder="Имя или команда"
            />
          </label>
          <label>
            Примечание <span className="optional">необязательно</span>
            <textarea
              name="notes"
              maxLength={4000}
              rows={3}
              defaultValue={service?.notes}
              placeholder="Что нужно знать об этом сервисе"
            />
          </label>
        </fieldset>
        {error && <ErrorNotice message={error} />}
        <div className="dialog-actions">
          <button
            type="button"
            className="button secondary"
            disabled={pending}
            onClick={onClose}
          >
            Отмена
          </button>
          <button type="submit" className="button primary" disabled={pending}>
            {pending ? (
              <>
                <LoaderCircle size={16} className="spin" />
                {service ? "Сохраняем…" : "Получаем сертификат…"}
              </>
            ) : service ? (
              "Сохранить изменения"
            ) : (
              "Добавить и проверить"
            )}
          </button>
        </div>
      </form>
    </Dialog>
  );
}
