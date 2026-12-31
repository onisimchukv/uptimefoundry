import '../styles/globals.css';
import { useEffect } from 'react';
import type { AppProps } from 'next/app';
import { useRouter } from 'next/router';
import { restoreAuthSession, setOnUnauthorizedHandler } from '../lib/api';

export default function App({ Component, pageProps }: AppProps) {
  const router = useRouter();

  useEffect(() => {
    restoreAuthSession();
    setOnUnauthorizedHandler(() => {
      if (router.pathname !== '/login') {
        void router.push('/login');
      }
    });
    return () => {
      setOnUnauthorizedHandler(null);
    };
  }, [router]);

  return <Component {...pageProps} />;
}
