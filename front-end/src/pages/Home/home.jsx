import { useState } from 'react'
import Navbar from '../../components/Navbar'
import './home.css'



function Home() {
  const [count, setCount] = useState(0)

  return (
    <>
      <Navbar />

    </>
  )
}

export default Home