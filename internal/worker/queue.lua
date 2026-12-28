-- 到期索引同时记录等待执行的时间和预留、执行阶段的租约期限。所有时间采用 Redis 时钟。
local index = KEYS[1]
local op, id = ARGV[1], ARGV[2]
local clock = redis.call('TIME')
local now = tonumber(clock[1]) * 1000 + math.floor(tonumber(clock[2]) / 1000)
if op == 'claim' then
    id = redis.call('ZRANGEBYSCORE', index, '-inf', now, 'LIMIT', 0, 1)[1]
    if not id then return {} end
end
local key = index .. ':' .. id
local state = redis.call('HGET', key, 'state')

-- 先写终态，再设置去重窗口，最后清索引。清理中途失败时仍以任务记录为准。
local function complete(status, reason)
    redis.call('HSET', key, 'state', status, 'reason', reason, 'owner', '')
    redis.call('PEXPIRE', key, ARGV[3])
    redis.call('ZREM', index, id)
    return status
end

if op == 'enqueue' then
    if state then
        if redis.call('HGET', key, 'kind') ~= ARGV[4] or redis.call('HGET', key, 'payload') ~= ARGV[5] then
            return -1
        end
        -- 修复旧记录缺失的索引，不提前调度待重试任务，也不改动活跃租约。
        if state == 'queued' or state == 'retrying' then
            local due = redis.call('HGET', key, 'retryAt') or now
            redis.call('ZADD', index, 'NX', due, id)
        end
        return 0
    end
    -- Lua 执行错误不回滚已完成的写入。先建索引，记录写入失败时撤销索引。
    redis.call('ZADD', index, now, id)
    local result = redis.pcall('HSET', key, 'kind', ARGV[4], 'payload', ARGV[5], 'state', 'queued', 'attempt', 0)
    if type(result) == 'table' and result.err then
        redis.pcall('ZREM', index, id)
        return result
    end
    return 1
end

if op == 'claim' then
    if state == 'canceling' then
        complete('canceled', 'user')
        return {}
    end
    -- 只允许等待中的任务和已过期的租约进入预留阶段。残留索引不能复活终态。
    if state ~= 'queued' and state ~= 'retrying' and state ~= 'reserved' and state ~= 'running' then
        if (state == 'succeeded' or state == 'failed' or state == 'canceled') and redis.call('PTTL', key) == -1 then
            redis.call('PEXPIRE', key, ARGV[3])
        end
        redis.call('ZREM', index, id)
        return {}
    end
    if state == 'retrying' then
        local due = tonumber(redis.call('HGET', key, 'retryAt') or 0)
        if due > now then
            redis.call('ZADD', index, due, id)
            return {}
        end
    end
    if tonumber(redis.call('HGET', key, 'attempt')) >= tonumber(ARGV[6]) then
        complete('failed', 'lease_expired')
        return {}
    end
    redis.call('HSET', key, 'state', 'reserved', 'owner', ARGV[4])
    redis.call('ZADD', index, now + tonumber(ARGV[5]), id)
    return {id, redis.call('HGET', key, 'kind'), redis.call('HGET', key, 'payload')}
end

if op == 'cancel' then
    if not state then return 'missing' end
    if state == 'queued' or state == 'retrying' or state == 'reserved' then return complete('canceled', 'user') end
    if state == 'running' then
        redis.call('HSET', key, 'state', 'canceling')
        return 'canceling'
    end
    return state
end

-- 每次预留都有独立凭据。过期或已被其他消费者接管的任务不能再启动、续租或提交结果。
if redis.call('HGET', key, 'owner') ~= ARGV[4] or tonumber(redis.call('ZSCORE', index, id) or 0) <= now then
    return 'lost'
end
if op == 'start' then
    if state ~= 'reserved' and state ~= 'running' then return 'lost' end
    local attempt = tonumber(redis.call('HGET', key, 'attempt'))
    redis.call('ZADD', index, now + tonumber(ARGV[5]), id)
    -- 同一持有者可在确认响应丢失后重新确认，不重复消耗次数。
    if state == 'reserved' then
        attempt = attempt + 1
        redis.call('HSET', key, 'state', 'running', 'attempt', attempt, 'reason', '')
    end
    return tostring(attempt)
end
if state ~= 'running' and state ~= 'canceling' then return 'lost' end
if op == 'renew' then
    if state == 'running' then redis.call('ZADD', index, now + tonumber(ARGV[5]), id) end
    return state
end
if op ~= 'finish' then return redis.error_reply('unknown operation') end
if state == 'canceling' then return complete('canceled', 'user') end
if ARGV[5] == '' then return complete('succeeded', '') end
if tonumber(redis.call('HGET', key, 'attempt')) >= tonumber(ARGV[6]) or ARGV[5] == 'unknown_handler' then
    return complete('failed', ARGV[5])
end
local due = now + tonumber(ARGV[7])
redis.call('HSET', key, 'state', 'retrying', 'reason', ARGV[5], 'owner', '', 'retryAt', due)
redis.call('ZADD', index, due, id)
return 'retrying'
