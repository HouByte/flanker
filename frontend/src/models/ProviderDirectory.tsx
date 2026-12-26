import { useMemo, useState } from "react";
import type { ModelCatalog, ModelCatalogProvider } from "../workbench/client";
import { ModelDrawer } from "./ModelDrawer";

interface ProviderDirectoryProps {
  catalog: ModelCatalog | null;
  onSelect: (provider: ModelCatalogProvider) => void;
  onClose: () => void;
}

export function ProviderDirectory({
  catalog,
  onSelect,
  onClose,
}: ProviderDirectoryProps) {
  const [query, setQuery] = useState("");
  const providers = useMemo(() => catalog?.providers ?? [], [catalog]);
  const groups = useMemo(() => catalog?.groups ?? [], [catalog]);

  const grouped = useMemo(() => {
    const needle = query.trim().toLowerCase();
    const filtered = providers.filter((provider) => {
      if (!needle) {
        return true;
      }
      return (
        provider.name.toLowerCase().includes(needle) ||
        provider.domain.toLowerCase().includes(needle) ||
        provider.key.toLowerCase().includes(needle)
      );
    });
    return groups
      .map((group) => ({
        group,
        providers: filtered.filter((provider) => provider.group === group),
      }))
      .filter((entry) => entry.providers.length > 0);
  }, [groups, providers, query]);

  return (
    <ModelDrawer
      title="选择服务商"
      subtitle="内置目录来自 Flanker 的本地元数据，不会发起任何网络请求。"
      onClose={onClose}
      wide
      footer={
        <span className="model-drawer-summary">
          共 {providers.length} 个服务商
        </span>
      }
    >
      <div className="model-directory-tools">
        <input
          className="model-search-input"
          type="search"
          value={query}
          placeholder="搜索服务商…"
          aria-label="搜索模型服务商"
          autoComplete="off"
          onChange={(event) => setQuery(event.target.value)}
        />
      </div>
      <div className="model-directory">
        {grouped.length ? (
          grouped.map((entry) => (
            <section className="model-directory-group" key={entry.group}>
              <h3>{entry.group}</h3>
              <ul>
                {entry.providers.map((provider) => (
                  <li key={provider.key}>
                    <button
                      className="model-provider-choice"
                      type="button"
                      onClick={() => onSelect(provider)}
                    >
                      <span className="model-avatar" aria-hidden="true">
                        {provider.mark}
                      </span>
                      <span className="model-provider-copy">
                        <strong>{provider.name}</strong>
                        <span>{provider.domain}</span>
                      </span>
                      <span className="model-provider-meta">
                        {provider.models.length} 个模型
                      </span>
                    </button>
                  </li>
                ))}
              </ul>
            </section>
          ))
        ) : (
          <p className="model-empty-inline">没有匹配的服务商。</p>
        )}
      </div>
    </ModelDrawer>
  );
}
