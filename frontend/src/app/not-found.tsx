import Link from "next/link";

export default function NotFound() {
  return (
    <div className="centered">
      <div className="centered-inner">
        <h1>Nothing at this address</h1>
        <p>Repository pages live at /r/owner/name.</p>
        <Link href="/" className="btn">
          Go to the library
        </Link>
      </div>
    </div>
  );
}
