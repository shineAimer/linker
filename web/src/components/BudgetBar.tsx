import { useState } from "react";
import { api, type TrafficBudget } from "../api";
import { useApp } from "../state";
import { currentNode } from "../simple";
import { useT } from "../i18n";
import { Modal, useToast } from "./ui";

const GiB = 1024 ** 3;
function amount(n: number) {
  if (n === 0) return "0";
  if (n < 1024) return `${n} B`;
  if (n < 1024 ** 2) return `${(n / 1024).toFixed(1)} KiB`;
  return n < GiB ? `${(n / 1024 ** 2).toFixed(1)} MiB` : `${+(n / GiB).toFixed(3)} GiB`;
}

export function BudgetBar({ value: b }: { value: TrafficBudget }) {
  const { t } = useT();
  const { status, refresh } = useApp();
  const toast = useToast();
  const [editing, setEditing] = useState(false);
  const [input, setInput] = useState("");
  const [saving, setSaving] = useState(false);
  const used = b.limit_bytes - b.remaining_bytes;
  const fraction = used / b.limit_bytes;
  const recorded = Math.round(Number(input) * GiB);
  const valid = !!input.trim() && Number.isFinite(recorded) && recorded >= 0 && recorded <= b.limit_bytes;
  const route = currentNode(status);
  const label = b.storage_error ? "meter.error" : b.blocked ? "meter.blocked" : b.warning ? "meter.low" : "meter.remaining";
  const save = async () => {
    if (!valid || saving) return;
    setSaving(true);
    try {
      await api.setBudget(recorded);
      setEditing(false);
      refresh();
    } catch (err) { toast.fail(err); }
    finally { setSaving(false); }
  };
  return (
    <div className="mt-2 flex items-center gap-3 border-t border-line pt-2 text-[12px]" data-budget>
      <span className="shrink-0 font-semibold">{b.name} · {t("meter.local")}</span>
      <div className="h-1.5 min-w-8 max-w-44 flex-1 overflow-hidden rounded-full bg-fg/10" role="meter"
        aria-label={b.name} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(100 * fraction)}>
        <div className={`h-full rounded-full ${b.blocked ? "bg-bad" : b.warning ? "bg-warn" : "bg-accent"}`}
          style={{ width: `${100 * fraction}%`, minWidth: used ? 2 : 0 }} />
      </div>
      <span className={`shrink-0 tabular-nums ${b.blocked ? "text-bad" : b.warning ? "text-warn" : "text-muted"}`}>
        {t(label)} {!b.storage_error && `${amount(b.remaining_bytes)} / ${amount(b.limit_bytes)}`}
      </span>
      {status?.running && route && <span className="ml-auto truncate">{route}</span>}
      <button className="shrink-0 text-accent2 hover:underline" onClick={() => { setInput(""); setEditing(true); }}>{t("meter.edit")}</button>
      {editing && (
        <Modal title={b.name + " · " + t("meter.edit")} onClose={() => setEditing(false)}
          footer={<>
            <button className="btn-ghost" onClick={() => setEditing(false)}>{t("backup.cancel")}</button>
            <button className="btn-primary" disabled={!valid || saving} onClick={save}>
              {valid && recorded === 0 ? t("meter.reset") : t("webdav.save")}
            </button>
          </>}>
          <div className="space-y-4 text-[13px]">
            <div className="flex justify-between"><span>{t("meter.base")} · {new Date(b.baseline_at).toLocaleDateString()}</span><span>{amount(b.baseline_bytes)}</span></div>
            <div className="flex justify-between"><span>{t("meter.local")}</span><span>↑ {amount(b.uploaded_bytes)}　↓ {amount(b.downloaded_bytes)}</span></div>
            <label className="block">{t("meter.input")}
              <input type="number" className="field mt-2 w-full" min={0} max={b.limit_bytes / GiB} step="any" value={input} onChange={e => setInput(e.target.value)} />
            </label>
          </div>
        </Modal>
      )}
    </div>
  );
}
