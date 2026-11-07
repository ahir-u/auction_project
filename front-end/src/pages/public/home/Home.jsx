import { useState } from 'react'
import Navbar from '../../../components/layout/Navbar'
import './Home.css'



function Home() {
  const [count, setCount] = useState(0)

  return (
    <>
      <Navbar />

    </>
  )
}

export default Home