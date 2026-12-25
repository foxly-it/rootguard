// Every number in the WebGUI follows the language the operator picked in the
// UI (useI18n().locale), not the browser's. Found 2026-12-25 while retaking
// the screenshots: sizes used toFixed, so the German UI showed "232.9 MiB",
// and the dashboard percentages used toLocaleString(undefined), so a German
// UI in an English browser showed "12.5 %" while an English UI on a German
// system showed "12,5 %".
const numberFormats = new Map<string, Intl.NumberFormat>();

function numberFormat(locale: string, fractionDigits: number) {
  const key = `${locale}:${fractionDigits}`;
  let format = numberFormats.get(key);
  if (!format) {
    format = new Intl.NumberFormat(locale, { minimumFractionDigits: fractionDigits, maximumFractionDigits: fractionDigits });
    numberFormats.set(key, format);
  }
  return format;
}

export function formatInteger(value: number, locale: string) {
  return numberFormat(locale, 0).format(value);
}

export function formatPercent(value: number, locale: string) {
  return `${numberFormat(locale, 1).format(value)} %`;
}

export function formatBytes(value: number, locale: string) {
  if (value < 1024) return `${formatInteger(value, locale)} B`;
  const units = ["KiB", "MiB", "GiB", "TiB"];
  let amount = value;
  let unit = -1;
  do {
    amount /= 1024;
    unit++;
  } while (amount >= 1024 && unit < units.length - 1);
  return `${numberFormat(locale, amount >= 10 ? 1 : 2).format(amount)} ${units[unit]}`;
}
