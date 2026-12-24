import { useEffect, useState } from 'react'
import Board from './Board'
import Factory from './Factory'

export default function App() {
  const [hash, setHash] = useState(location.hash)
  useEffect(() => {
    const on = () => setHash(location.hash)
    addEventListener('hashchange', on)
    return () => removeEventListener('hashchange', on)
  }, [])
  return hash === '#board' ? <Board /> : <Factory />
}
