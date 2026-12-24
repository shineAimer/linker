const GiB = 1024 ** 3;
export function amount(n: number) {
  if (n === 0) return "0";
  if (n < 1024) return `${n} B`;
  if (n < 1024 ** 2) return `${(n / 1024).toFixed(1)} KiB`;
  return n < GiB ? `${(n / 1024 ** 2).toFixed(1)} MiB` : `${+(n / GiB).toFixed(3)} GiB`;
}
