import express from 'express';
import crypto from 'node:crypto';

const app = express();
const PORT = process.env.PORT || 3001;

app.use(express.json());

// 简单的内存存储（示例用，重启后重置）
const todos = [
  { id: crypto.randomUUID(), title: '熟悉项目结构', done: true },
  { id: crypto.randomUUID(), title: '通过 /api/todos 增删待办', done: false },
];

const api = express.Router();

// 健康检查
api.get('/health', (req, res) => {
  res.json({
    status: 'ok',
    uptime: process.uptime(),
    timestamp: new Date().toISOString(),
  });
});

// 查询全部待办
api.get('/todos', (req, res) => {
  res.json({ todos });
});

// 新增待办
api.post('/todos', (req, res) => {
  const title = (req.body?.title ?? '').trim();
  if (!title) {
    return res.status(400).json({ error: 'title 不能为空' });
  }
  const todo = { id: crypto.randomUUID(), title, done: false };
  todos.unshift(todo);
  res.status(201).json({ todo });
});

// 删除待办
api.delete('/todos/:id', (req, res) => {
  const idx = todos.findIndex((t) => t.id === req.params.id);
  if (idx === -1) {
    return res.status(404).json({ error: 'todo 不存在' });
  }
  const [removed] = todos.splice(idx, 1);
  res.json({ removed });
});

app.use('/api', api);

// 未匹配到的 /api 路由统一返回 404 JSON
app.use('/api', (req, res) => {
  res.status(404).json({ error: 'Not Found' });
});

// 统一错误处理（含 JSON 解析错误）
app.use((err, req, res, next) => {
  console.error(err);
  res.status(err.status || 500).json({ error: err.message || 'Internal Server Error' });
});

app.listen(PORT, '0.0.0.0', () => {
  console.log(`Backend listening on http://0.0.0.0:${PORT}`);
});
