// Quy tắc kiểm tra mật khẩu phía giao diện.
export const PASSWORD_MIN = 8;

export function passwordIssues(pw = '') {
  const issues = [];
  if (pw.length < PASSWORD_MIN) issues.push(`Tối thiểu ${PASSWORD_MIN} ký tự`);
  if (!/[A-Za-zÀ-ỹ]/.test(pw)) issues.push('Có ít nhất 1 chữ cái');
  if (!/\d/.test(pw)) issues.push('Có ít nhất 1 chữ số');
  return issues;
}

// 0–4, dùng cho thanh đo độ mạnh.
export function passwordStrength(pw = '') {
  if (!pw) return 0;
  let score = 0;
  if (pw.length >= PASSWORD_MIN) score += 1;
  if (pw.length >= 12) score += 1;
  if (/[a-z]/.test(pw) && /[A-Z]/.test(pw)) score += 1;
  if (/\d/.test(pw) && /[^A-Za-z0-9]/.test(pw)) score += 1;
  return Math.min(4, score);
}
