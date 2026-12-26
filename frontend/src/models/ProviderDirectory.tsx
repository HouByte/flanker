import { useMemo, useState } from "react";
import type { ModelCatalog, ModelCatalogProvider, ModelCatalogVariant } from "../workbench/client";
import { Icon } from "../components/Icons";

interface ProviderDirectoryProps {
  catalog: ModelCatalog | null;
  onSelect: (provider: ModelCatalogProvider, variant: ModelCatalogVariant) => void;
  onBack: () => void;
}

export function ProviderDirectory({ catalog, onSelect, onBack }: ProviderDirectoryProps) {
  const [query, setQuery] = useState("");
  const [expandedKey, setExpandedKey] = useState<string | null>(null);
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

  const handleProvider = (provider: ModelCatalogProvider) => {
    if (provider.variants.length === 1) {
      const variant = provider.variants[0];
      if (variant) {
        onSelect(provider, variant);
      }
      return;
    }
    setExpandedKey((current) => (current === provider.key ? null : provider.key));
  };

  return (
    <div className="model-page">
      <header className="model-flow-head">
        <button className="btn ghost model-back-btn" type="button" onClick={onBack}>
          <Icon name="arrow-left" size={13} />
          返回
        </button>
        <div className="model-flow-copy">
          <h1>选择服务商</h1>
        </div>
        <ol className="model-steps" aria-label="添加提供方进度">
          <li className="model-step is-active">
            <span className="model-step-dot">1</span>
            服务商与凭据
          </li>
          <li className="model-step">
            <span className="model-step-dot">2</span>
            选择模型
          </li>
        </ol>
      </header>
      <div className="model-provider-picker">
        <div className="model-picker-toolbar">
          <div className="model-search-shell">
            <Icon name="search" size={13} />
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
          <span className="model-count">{providers.length} 个服务商</span>
        </div>
        <div className="model-provider-groups">
          {grouped.map((entry) => (
            <section className="model-provider-group" key={entry.group}>
              <div className="model-provider-group-label">{entry.group}</div>
              {entry.providers.map((provider) => (
                <div key={provider.key}>
                  <button
                    className={"model-provider-choice" +
                      (expandedKey === provider.key ? " is-selected" : "")}
                    type="button"
                    onClick={() => handleProvider(provider)}
                  >
                    <span className="model-avatar sm">{provider.mark}</span>
                    <span className="name">{provider.name}</span>
                    <span className="model-provider-choice-meta">
                      {provider.variants.length === 1
                        ? provider.variants[0]?.label
                        : provider.variants.length + " 个版本"}
                    </span>
                  </button>
                  {expandedKey === provider.key
                    ? provider.variants.map((variant) => (
                      <button
                        className="model-provider-choice model-provider-variant"
                        type="button"
                        key={variant.key}
                        onClick={() => onSelect(provider, variant)}
                      >
                        <span className="model-provider-variant-mark" />
                        <span className="name">{variant.label}</span>
                        <span className="model-provider-choice-meta">
                          {variant.endpoint || "自定义地址"}
                        </span>
                      </button>
                    ))
                    : null}
                </div>
              ))}
            </section>
          ))}
          {!grouped.length ? (
            <p className="model-empty-state">没有匹配的服务商。</p>
          ) : null}
        </div>
      </div>
    </div>
  );
}
