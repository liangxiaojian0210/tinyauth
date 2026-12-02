import { useEffect, useState } from 'react';

export default function App() {
  const [todos, setTodos] = useState([]);
  const [title, setTitle] = useState('');
  const [status, setStatus] = useState('加载中…');

  async function fetchTodos() {
    try {
      const res = await fetch('/api/todos');
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = await res.json();
      setTodos(data.todos);
      setStatus('');
    } catch (err) {
      setStatus(`接口异常：${err.message}`);
    }
  }

  useEffect(() => {
    fetchTodos();
  }, []);

  async function addTodo(e) {
    e.preventDefault();
    const value = title.trim();
    if (!value) return;
    const res = await fetch('/api/todos', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ title: value }),
    });
    if (res.ok) {
      const { todo } = await res.json();
      setTodos((prev) => [todo, ...prev]);
      setTitle('');
    }
  }

  async function removeTodo(id) {
    const res = await fetch(`/api/todos/${id}`, { method: 'DELETE' });
    if (res.ok) {
      setTodos((prev) => prev.filter((t) => t.id !== id));
    }
  }

  return (
    <main className="container">
      <h1>
        Nginx <span className="arrow">→</span> React <span className="arrow">→</span> Express
      </h1>
      <p className="subtitle">
        前端静态资源与后端 <code>/api</code> 接口共用 80 端口，由 nginx 统一路径转发
      </p>

      <form className="add-form" onSubmit={addTodo}>
        <input
          value={title}
          onChange={(e) => setTitle(e.target.value)}
          placeholder="输入待办事项…"
          aria-label="待办标题"
        />
        <button type="submit">添加</button>
      </form>

      {status && <p className="status">{status}</p>}

      <ul className="todo-list">
        {todos.map((t) => (
          <li key={t.id} className={t.done ? 'done' : ''}>
            <span>{t.title}</span>
            <button onClick={() => removeTodo(t.id)} aria-label={`删除 ${t.title}`}>
              ✕
            </button>
          </li>
        ))}
      </ul>

      {!status && todos.length === 0 && <p className="empty">暂无待办，添加一条试试。</p>}
    </main>
  );
}
