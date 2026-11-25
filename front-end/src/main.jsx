import { createRoot } from 'react-dom/client'
import AuthProvider from "./context/AuthProvider";
import ThemeProvider from "./context/ThemeProvider";

import './index.css'
import App from './App'
//run: npm install lucide-react for icons

createRoot(document.getElementById("root")).render(
  <ThemeProvider>
    <AuthProvider>
      <App />
    </AuthProvider>
  </ThemeProvider>
);