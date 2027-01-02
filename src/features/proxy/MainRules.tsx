import { UniFiSelect } from "../../components/v5/primitives/FormPrimitives";
import { useEffect, useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { httpRaw } from "../../lib/http.ts";

interface Rule {
  type: string;
  payload: string;
  proxy: string;
}

export function MainRules() {
  const [rules, setRules] = useState<Rule[]>();
  const [attempt, setAttempt] = useState(0);
  const [failed, setFailed] = useState(false);
  const [query, setQuery] = useState("");
  const [type, setType] = useState("");
  const [limit, setLimit] = useState(50);

  useEffect(() => {
    const ctrl = new AbortController();
    void httpRaw("/api/v1/mihomo/rules", { signal: ctrl.signal, cache: "no-store" })
      .then(async res => {
        const data = await res.json();
        if (!res.ok || !Array.isArray(data.rules)) throw new Error();
        if (!ctrl.signal.aborted) setRules(data.rules);
      })
      .catch((_error) => { if (!ctrl.signal.aborted) setFailed(true); });
    return () => ctrl.abort();
  }, [attempt]);

  const types = useMemo(() => [...new Set(rules?.map(r => r.type))], [rules]);
  const matches = useMemo(() => {
    const q = query.trim().toLowerCase();
    return rules?.map((rule, i) => ({ ...rule, number: i + 1 })).filter(r =>
      (!type || r.type === type) && `${r.type} ${r.payload} ${r.proxy}`.toLowerCase().includes(q)
    ) ?? [];
  }, [rules, query, type]);

  return (
    <section className="u5-m-card min-w-0 p-3 text-xs">
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="font-medium">{failed ? tr("主规则不可用") : tr("主规则")} {rules && `${matches.length} / ${rules.length}`}</h3>
        <label className="u5-search min-w-0 flex-1">
          <input type="search" aria-label={tr("搜索主规则")} placeholder={tr("搜索主规则")}
            value={query} onChange={e => { setQuery(e.target.value); setLimit(50); }} />
        </label>
        {failed ? (
          <button type="button" className="u5-btn u5-btn-secondary" onClick={() => {
            setFailed(false);
            setAttempt(n => n + 1);
          }}>{tr("重试")}</button>
        ) : (
          <UniFiSelect ariaLabel={tr("匹配类型")} value={type}
            onChange={value => { setType(value); setLimit(50); }}
            options={[{ value: "", label: tr("全部") }, ...types.map(value => ({ value, label: value }))]} />
        )}
      </div>
      <ol className="mt-2 max-h-80 overflow-y-auto divide-y divide-[var(--u5-hairline)]">
        {matches.slice(0, limit).map(r => (
          <li key={r.number} className="grid grid-cols-[1fr_2fr_1fr] gap-2 py-2 [overflow-wrap:anywhere]">
            <span>{r.number}. {r.type}</span><span>{r.payload || "—"}</span><span>{r.proxy}</span>
          </li>
        ))}
      </ol>
      {matches.length > limit && <button type="button" className="u5-btn u5-btn-ghost" onClick={() => setLimit(limit + 50)}>{tr("更多规则")}</button>}
    </section>
  );
}
