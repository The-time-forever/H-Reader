export function newStreamRequestID() {
  return Array.from(crypto.getRandomValues(new Uint32Array(4))).join('-');
}

export function createStreamEventBuffer() {
  let nextSequence = 0;
  const pending = new Map();

  return (event = {}) => {
    const { sequence, text } = event;
    if (!Number.isSafeInteger(sequence) || sequence < nextSequence ||
        typeof text !== 'string' || pending.has(sequence)) {
      return [];
    }

    pending.set(sequence, event);
    const ready = [];
    while (pending.has(nextSequence)) {
      ready.push(pending.get(nextSequence));
      pending.delete(nextSequence);
      nextSequence++;
    }
    return ready;
  };
}

export function createStreamChunkBuffer() {
  const accept = createStreamEventBuffer();
  return event => accept(event).map(chunk => chunk.text).join('');
}
