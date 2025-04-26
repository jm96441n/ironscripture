document.querySelector('.share-button').addEventListener('click', async () => {
  // Get the current verse content
  const verseTitle = document.querySelector('.daily-verse-chapter').textContent
  const verseContent = document
    .querySelector('.daily-verse-content')
    .textContent.trim()

  // Prepare share data
  const shareData = {
    title: 'Lifts & Lamentations',
    text: `${verseTitle}\n\n${verseContent}\n\n#LiftsAndLamentations`,
    url: window.location.href,
  }

  // Use the Web Share API if available
  if (navigator.share) {
    try {
      await navigator.share(shareData)
      console.log('Verse shared successfully')
    } catch (err) {
      console.log('Error sharing:', err)
      // Fall back to clipboard copy if sharing fails
      fallbackShare(shareData)
    }
  } else {
    // Fall back to clipboard copy for browsers without share API
    fallbackShare(shareData)
  }
})

// Fallback function to copy text to clipboard
function fallbackShare(shareData) {
  // Create a textarea to copy text
  const textarea = document.createElement('textarea')
  textarea.value = `${shareData.text}\n${shareData.url}`
  textarea.style.position = 'fixed'
  document.body.appendChild(textarea)
  textarea.select()

  try {
    document.execCommand('copy')
    alert('Verse copied to clipboard!')
  } catch (err) {
    console.error('Failed to copy:', err)
    alert('Could not share verse. Please try again.')
  }

  document.body.removeChild(textarea)
}
