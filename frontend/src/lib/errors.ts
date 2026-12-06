/** An API response with a non-success status. `message` is the server's own explanation. */
export class HttpError extends Error {
	readonly status: number;

	constructor(message: string, status: number) {
		super(message);
		this.name = 'HttpError';
		this.status = status;
	}
}

/** A failure reported inside an open event stream. `message` is safe to show. */
export class StreamError extends Error {
	constructor(message: string) {
		super(message);
		this.name = 'StreamError';
	}
}
