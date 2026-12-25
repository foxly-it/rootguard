import { describe, expect, it } from "vitest";
import { formatBytes, formatInteger, formatPercent } from "./format";

describe("number formatting follows the UI language", () => {
  it("uses the decimal separator of the chosen locale for sizes", () => {
    const value = 232.9 * 1024 * 1024;
    expect(formatBytes(value, "de")).toBe("232,9 MiB");
    expect(formatBytes(value, "en")).toBe("232.9 MiB");
  });

  it("keeps two decimals below 10 and plain bytes below 1 KiB", () => {
    expect(formatBytes(1024, "de")).toBe("1,00 KiB");
    expect(formatBytes(1536, "en")).toBe("1.50 KiB");
    expect(formatBytes(512, "de")).toBe("512 B");
  });

  it("formats percentages and counts per locale", () => {
    expect(formatPercent(12.5, "de")).toBe("12,5 %");
    expect(formatPercent(12.5, "en")).toBe("12.5 %");
    expect(formatInteger(12345, "de")).toBe("12.345");
    expect(formatInteger(12345, "en")).toBe("12,345");
  });
});
