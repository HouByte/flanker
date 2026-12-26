import type { ModelBinding } from "../workbench/client";
import { formatLabel } from "./modelLabels";

interface ModelFormatExpanderProps {
  binding: ModelBinding;
  expanded: boolean;
  onToggle: () => void;
}

export function ModelFormatExpander({
  binding,
  expanded,
  onToggle,
}: ModelFormatExpanderProps) {
  const native = binding.native_formats.length
    ? binding.native_formats.map(formatLabel).join("、")
    : "未声明";
  return (
    <div className="model-format">
      <button
        className="model-format-toggle"
        type="button"
        aria-expanded={expanded}
        onClick={onToggle}
      >
        <span className="model-format-value">
          {formatLabel(binding.upstream_format ?? binding.recommended_format)}
        </span>
        <span className="model-format-hint">
          {expanded ? "收起上游格式" : "查看上游格式"}
        </span>
      </button>
      {expanded ? (
        <dl className="model-format-detail">
          <div>
            <dt>原生格式</dt>
            <dd>{native}</dd>
          </div>
          <div>
            <dt>推荐格式</dt>
            <dd>{formatLabel(binding.recommended_format)}</dd>
          </div>
          <div>
            <dt>上游格式</dt>
            <dd>{formatLabel(binding.upstream_format)}</dd>
          </div>
          <div>
            <dt>解析地址</dt>
            <dd>{binding.resolved_base_url ?? "未声明"}</dd>
          </div>
        </dl>
      ) : null}
    </div>
  );
}
