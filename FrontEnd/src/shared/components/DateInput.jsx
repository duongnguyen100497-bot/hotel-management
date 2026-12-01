import { CalendarDays } from 'lucide-react';
import { formatDate } from '../utils/formatters.js';

// Input chọn ngày hiển thị thống nhất theo định dạng dd/mm/yyyy trên UI,
// trong khi vẫn giữ giá trị ISO YYYY-MM-DD và lịch native ở bên dưới để tương thích backend.
export default function DateInput({
  id,
  name,
  value,
  min,
  max,
  onChange,
  placeholder = 'dd/mm/yyyy',
  className = '',
  displayClassName = '',
  showIcon = true,
  disabled = false,
  ...rest
}) {
  const formatted = value ? formatDate(value) : '';

  return (
    <div
      className={`relative flex items-center justify-between gap-2 ${disabled ? 'cursor-not-allowed opacity-60' : 'cursor-pointer'} ${className}`}
    >
      <span className={`truncate ${formatted ? displayClassName : 'font-normal text-slate-400'}`}>
        {formatted || placeholder}
      </span>
      {showIcon && <CalendarDays size={15} className="shrink-0 text-slate-400" aria-hidden="true" />}
      <input
        id={id}
        name={name}
        type="date"
        value={value || ''}
        min={min}
        max={max}
        disabled={disabled}
        onChange={onChange}
        onClick={(e) => {
          if (disabled) return;
          try {
            e.currentTarget.showPicker?.();
          } catch {
            /* browsers without showPicker fall back to native click */
          }
        }}
        className="absolute inset-0 h-full w-full cursor-pointer opacity-0 disabled:cursor-not-allowed"
        {...rest}
      />
    </div>
  );
}
