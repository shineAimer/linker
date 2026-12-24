import { useState } from "react";
import { api, type TrafficBudget } from "../api";
import { useApp } from "../state";
import { useT } from "../i18n";
import { Modal, useToast } from "./ui";
import { amount } from "./budgetAmount";

export function PlanBinding({ value: b }: { value: TrafficBudget }) {
  const { t } = useT();
  const { refresh } = useApp();
  const toast = useToast();
  const [open, setOpen] = useState(false);
  const [link, setLink] = useState("");
  const [day, setDay] = useState("");
  const [interval, setIntervalValue] = useState("6h");
  const [busy, setBusy] = useState(false);
  const [removing, setRemoving] = useState(false);
  const [failure, setFailure] = useState("");
  const bound = !!b.subscription;
  const valid = (!day || (/^\d+$/.test(day) && +day >= 1 && +day <= 31)) &&
    (bound || /^https:\/\/[^\s/]+/i.test(link.trim()));
  const intervals = ["0", "1h", "6h", "12h", "24h"];
  if (!intervals.includes(interval)) intervals.push(interval);
  const close = () => {
    setOpen(false);
    setLink("");
    setRemoving(false);
    setFailure("");
  };
  const show = () => {
    setDay(b.reset_day ? String(b.reset_day) : "");
    setIntervalValue(bound ? b.interval?.replace(/h0m0s$/, "h") || "0" : "6h");
    setOpen(true);
  };
  const act = async (kind: "save" | "sync" | "remove") => {
    if (busy) return;
    setBusy(true);
    setFailure("");
    try {
      const settings = { name: b.name, interval, reset_day: Number(day) };
      if (kind === "remove") await api.removeSubscription(b.name);
      else if (kind === "sync") {
        const [r] = await api.updateSubscriptions([b.name]);
        if (!r || r.error) throw new Error("sync");
      } else if (bound) await api.setSubscription(settings);
      else await api.addSubscription({ ...settings, metered: true, url: link.trim() });
      close();
      toast.ok(t(kind === "remove" ? "meter.unbound" : kind === "save" && bound ? "meter.saved" : "meter.synced"));
    } catch {
      // Never put a provider URL, even a malformed one, into the UI or logs.
      setFailure(t("meter.planFailure"));
    } finally {
      setBusy(false);
      refresh();
    }
  };
  return <>
    <button className={`shrink-0 hover:underline ${b.sync_failed ? "text-warn" : "text-accent2"}`} onClick={show} data-plan-bind>
      {t(b.sync_failed ? "meter.retry" : bound ? "meter.manage" : "meter.bind")}
    </button>
    {open && <Modal title={b.name + " · " + t(bound ? "meter.manage" : "meter.bind")} onClose={() => { if (!busy) close(); }}
      footer={<>
        {bound && !removing && <button className="btn-ghost mr-auto" disabled={busy} onClick={() => setRemoving(true)}>{t("meter.unlink")}</button>}
        <button className="btn-ghost" disabled={busy} onClick={() => removing ? setRemoving(false) : close()}>{t("backup.cancel")}</button>
        {removing ? <button className="btn-primary" disabled={busy} onClick={() => act("remove")}>{t("meter.unlink")}</button> :
          <button className="btn-primary" disabled={busy || !valid} onClick={() => act("save")}>{t(bound ? "webdav.save" : "meter.bindSync")}</button>}
      </>}>
      {removing ? <p>{t("meter.unlinkConfirm")}</p> :
      <div className="space-y-4 text-[13px]">
        {bound ? <div className="flex items-center justify-between gap-2">
          <div>{t("meter.reported")}　{b.provider_used_bytes == null ? "—" : amount(b.provider_used_bytes)}
            <div className="mt-1 text-[12px] text-muted">{b.synced_at && new Date(b.synced_at).toLocaleString()}</div>
          </div>
          <button className="btn-ghost" disabled={busy} onClick={() => act("sync")}>{t("meter.refresh")}</button>
        </div> :
        <label className="block">{t("sub.url")}
          <input type="password" autoComplete="off" spellCheck={false} className="field mt-2 w-full" placeholder="https://" value={link} onChange={e => setLink(e.target.value)} />
        </label>}
        <div className="grid grid-cols-2 gap-3">
          <label>{t("meter.interval")}
            <select className="field mt-2 w-full" value={interval} onChange={e => setIntervalValue(e.target.value)}>
              {intervals.map(i => <option key={i} value={i}>{i === "0" ? t("meter.manual") : i}</option>)}
            </select>
          </label>
          <label>{t("meter.resetDay")}
            <input type="number" min={1} max={31} step={1} placeholder={t("meter.manual")} className="field mt-2 w-full" value={day} onChange={e => setDay(e.target.value)} />
          </label>
        </div>
      </div>}
      {failure && <p role="alert" className="mt-3 text-[12px] text-bad">{failure}</p>}
    </Modal>}
  </>;
}
