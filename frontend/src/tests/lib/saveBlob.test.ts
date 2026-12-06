import { afterEach, describe, expect, it, vi } from "vitest";
import { saveBlob } from "#lib/utils/saveBlob.ts";

describe("saveBlob", () => {
	afterEach(() => {
		vi.restoreAllMocks();
	});

	it("clicks a temporary download link and revokes the object URL", () => {
		const blob = new Blob(["a,b"], { type: "text/csv" });
		const createObjectURL = vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:saved");
		const revokeObjectURL = vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
		const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});

		saveBlob(blob, "report.csv");

		expect(createObjectURL).toHaveBeenCalledWith(blob);
		expect(click).toHaveBeenCalledOnce();
		const link = click.mock.contexts[0] as HTMLAnchorElement;
		expect(link.href).toBe("blob:saved");
		expect(link.download).toBe("report.csv");
		expect(link.isConnected).toBe(false);
		expect(revokeObjectURL).toHaveBeenCalledWith("blob:saved");
	});
});
