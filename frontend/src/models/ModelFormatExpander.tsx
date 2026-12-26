import { formatLabel } from "./modelLabels";

interface ModelFormatExpanderProps {
  format: string | null;
  recommended: string | null;
  onEdit?: () => void;
}

export function ModelFormatExpander({
  format,
  recommended,
  onEdit,
}: ModelFormatExpanderProps) {
  const effective = format ?? recommended;
  const className = "model-cap is-format";
  const text = effective ? formatLabel(effective) : "未声明";

  if (!onEdit) {
    return <span className={className}>{text}</span>;
  }

  return (
    <button className={"model-format-edit " + className} type="button" onClick={onEdit}>
      {text}
    </button>
  );
}
