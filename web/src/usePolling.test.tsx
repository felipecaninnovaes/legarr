import { act, renderHook } from "@testing-library/react";
import { usePolling } from "./usePolling";

function setVisible(visible: boolean) {
  vi.spyOn(document, "visibilityState", "get").mockReturnValue(
    visible ? "visible" : "hidden",
  );
  document.dispatchEvent(new Event("visibilitychange"));
}

const advance = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

/** A load function whose calls the test settles by hand. */
function manual() {
  const calls: {
    resolve: (v: string) => void;
    reject: (e: Error) => void;
    signal: AbortSignal;
  }[] = [];
  const load = (signal: AbortSignal) =>
    new Promise<string>((resolve, reject) =>
      calls.push({ resolve, reject, signal }),
    );
  return { calls, load };
}

describe("usePolling", () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it("CA29: loads at once and then every 5 s", async () => {
    const load = vi.fn(async () => "x");
    const { result, unmount } = renderHook(() => usePolling(load));
    expect(load).toHaveBeenCalledTimes(1);
    await advance(4999);
    expect(load).toHaveBeenCalledTimes(1);
    expect(result.current.data).toBe("x");
    await advance(1);
    expect(load).toHaveBeenCalledTimes(2);
    await advance(10_000);
    expect(load).toHaveBeenCalledTimes(4);
    unmount();
    await advance(10_000);
    expect(load).toHaveBeenCalledTimes(4);
  });

  it("CA29: stops while the tab is hidden and loads at once on return", async () => {
    const load = vi.fn(async () => "x");
    renderHook(() => usePolling(load));
    await advance(0);
    act(() => setVisible(false));
    await advance(60_000);
    expect(load).toHaveBeenCalledTimes(1);
    act(() => setVisible(true));
    expect(load).toHaveBeenCalledTimes(2);
    await advance(5000);
    expect(load).toHaveBeenCalledTimes(3);
  });

  it("refresh loads at once and drops the late answer of an older call", async () => {
    const { calls, load } = manual();
    const { result } = renderHook(() => usePolling(load));
    act(() => void result.current.refresh());
    expect(calls).toHaveLength(2);
    expect(calls[0].signal.aborted).toBe(true);
    await act(async () => calls[1].resolve("new"));
    await act(async () => calls[0].resolve("old"));
    expect(result.current.data).toBe("new");
  });

  it("keeps the last data on an error, until the next success", async () => {
    const { calls, load } = manual();
    const { result } = renderHook(() => usePolling(load));
    await act(async () => calls[0].resolve("one"));
    await advance(5000);
    await act(async () => calls[1].reject(new Error("down")));
    expect(result.current).toMatchObject({
      data: "one",
      error: new Error("down"),
    });
    await advance(5000);
    await act(async () => calls[2].resolve("two"));
    expect(result.current.data).toBe("two");
    expect(result.current.error).toBeUndefined();
  });

  it("does not pile up calls on a slow server, but gives up on a stuck one", async () => {
    const { calls, load } = manual();
    renderHook(() => usePolling(load));
    await advance(29_999);
    expect(calls).toHaveLength(1);
    await advance(1);
    expect(calls).toHaveLength(2);
    expect(calls[0].signal.aborted).toBe(true);
  });

  it("loads again when load changes", async () => {
    const one = async () => "one";
    const two = async () => "two";
    const { result, rerender } = renderHook(({ load }) => usePolling(load), {
      initialProps: { load: one },
    });
    await advance(0);
    rerender({ load: two });
    await advance(0);
    expect(result.current.data).toBe("two");
  });
});
