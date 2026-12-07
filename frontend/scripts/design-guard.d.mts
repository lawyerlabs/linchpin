// Types for the tests that import the plain-Node guard; TypeScript reads this instead of checking the script.
export function countLine(line: string, isRoute: boolean): Record<string, number>;
export function maskTokenBlocks(text: string): string;
export function styleLiteralCounts(text: string, isSvelte: boolean): number[];
