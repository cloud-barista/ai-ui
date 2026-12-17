import { useCallback, useEffect, useState } from 'react'
import { errorText } from './client'

/** Loads once, and again when reload() is called or the inputs change. */
export function useLoad<T>(fn: () => Promise<T>, deps: unknown[]) {
  const [data, setData] = useState<T | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [loading, setLoading] = useState(true)
  const [tick, setTick] = useState(0)

  // eslint-disable-next-line react-hooks/exhaustive-deps
  const run = useCallback(fn, deps)
  useEffect(() => {
    let live = true
    setLoading(true)
    run()
      .then((v) => {
        if (live) {
          setData(v)
          setError(null)
        }
      })
      .catch((e: unknown) => {
        if (live) setError(errorText(e))
      })
      .finally(() => {
        if (live) setLoading(false)
      })
    return () => {
      live = false
    }
  }, [run, tick])

  return { data, error, loading, reload: () => setTick((t) => t + 1) }
}
